package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaterui "github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/bridge"
	"pi.desktop/internal/workspace"
)

const appVersion = "0.0.1"

func projectRoot() string {
	if override := os.Getenv("PI_PROJECT_ROOT"); override != "" {
		return override
	}
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "desktop", "pi-sidecar", "package.json")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func main() {
	started := time.Now()
	fixture := flag.Bool("fixture", false, "run the isolated UI regression fixture")
	storybook := flag.Bool("storybook", false, "run the interactive native UI component Storybook")
	story := flag.String("story", "overview", "initial story ID when running with --storybook")
	newWindowFlag := flag.Bool("new-window", false, "open a new independent window")
	benchmark := flag.String("benchmark", "", "measure isolated native controller-to-view updates")
	animationBenchmark := flag.String("animation-benchmark", "", "measure isolated native animation frame cadence")
	capture := flag.String("capture", "", "capture the native window to a PNG and exit")
	probe := flag.String("probe", "", "verify the installed native window and Pi bridge")
	fixturePage := flag.String("fixture-page", "home", "fixture state: home, conversation, approval, settings, files, diff")
	theme := flag.String("theme", "", "override appearance for regression checks")
	flag.Parse()
	if *benchmark != "" || *animationBenchmark != "" || *storybook {
		*fixture = true
	}
	mygo.App.SetName("Pi Desktop")
	mygo.App.SetVersion(appVersion)
	if *fixture {
		dir, err := os.MkdirTemp("", "pi-desktop-qa-")
		if err != nil {
			log.Fatal(err)
		}
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
	if !*newWindowFlag && !*storybook && !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if !*fixture {
		language := "zh-Hans"
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && storedUILanguage(dir) == "en" {
			language = "en"
		}
		mygo.Use(updaterui.New(updater.Options{Language: language}))
	}

	var (
		hubMu   sync.Mutex
		windows = map[int]*desktop{}
		nextWin = 0
		client  *bridge.Client
		files   fileService
		bootErr string
		dir     string
	)
	var openWindow func(initialWorkspace string, isPrimary bool) *desktop

	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if slices.Contains(args, "--new-window") && openWindow != nil {
			mygo.RunOnMain(func() { openWindow("", false) })
			return
		}
		hubMu.Lock()
		var target *desktop
		for _, w := range windows {
			if w.window != nil {
				target = w
				break
			}
		}
		hubMu.Unlock()
		if target != nil && target.window != nil {
			target.window.Restore()
			target.window.Show()
			target.window.Focus()
		}
	})

	var quitting sync.Once
	ready := false
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if ready {
			return
		}
		hubMu.Lock()
		all := make([]*desktop, 0, len(windows))
		for _, w := range windows {
			all = append(all, w)
		}
		hubMu.Unlock()
		if len(all) == 0 && client == nil {
			return
		}
		e.PreventDefault()
		quitting.Do(func() {
			for _, w := range all {
				w.closed.Store(true)
			}
			go func() {
				if client != nil {
					_ = client.Close()
				}
				for _, w := range all {
					if w.store != nil {
						w.store.flush()
					}
				}
				mygo.RunOnMain(func() { ready = true; mygo.App.Quit() })
			}()
		})
	})

	mygo.App.WhenReady(func() {
		var err error
		dir, err = mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatal(err)
		}
		resources, err := mygo.App.Path(mygo.PathResources)
		if err != nil {
			log.Fatal(err)
		}

		broadcastEvent := func(event bridge.Event) {
			hubMu.Lock()
			list := make([]*desktop, 0, len(windows))
			for _, w := range windows {
				list = append(list, w)
			}
			hubMu.Unlock()
			for _, w := range list {
				w.queueEvent(event)
			}
		}

		if !*fixture {
			cmd := bridge.Launch(projectRoot(), resources, dir)
			files = workspace.New(cmd.Env)
			client, err = bridge.Start(cmd, broadcastEvent)
			if err != nil {
				bootErr = err.Error()
			}
		}

		openWindow = func(initialWorkspace string, isPrimary bool) *desktop {
			hubMu.Lock()
			nextWin++
			winID := nextWin
			hubMu.Unlock()

			var d *desktop
			d = newDesktop(func(fn func()) {
				if d.window != nil {
					d.window.Update(fn)
				} else {
					mygo.RunOnMain(fn)
				}
			})
			d.winPrefix = fmt.Sprintf("w%d-", winID)
			initKey := d.winPrefix + "draft-0"
			d.views = map[string]*conversation{
				initKey: newConversation(initKey, initialWorkspace, initialState()),
			}
			d.active = initKey
			d.openNewWindow = func(ws string) {
				mygo.RunOnMain(func() { openWindow(ws, false) })
			}
			d.loadPreferences(dir)
			if initialWorkspace != "" {
				d.current().Workspace = initialWorkspace
			}
			if !*fixture {
				d.updates = nativeUpdates{enabled: mygo.Updater.Enabled()}
				updater.OnChange(func() { d.schedule(func() {}) })
			}
			if *theme != "" {
				d.preferences.Theme = *theme
			}
			if isPrimary {
				mygo.Theme.SetSource(themeSourceFor(d.preferences.Theme))
			}
			if *storybook {
				initStorybook(d, *story)
				if *theme != "" {
					d.preferences.Theme = *theme
				}
			} else if *fixture {
				loadFixture(d, *fixturePage)
			} else {
				d.files = files
				if bootErr != "" {
					d.current().Error = bootErr
				} else {
					d.client = client
				}
			}

			preset := resolveThemePreset(d.preferences.Theme, d.preferences.DarkPreset, mygo.Theme.IsDark())
			background := "#fafafa"
			if preset == "dark" {
				background = "#191d20"
			}
			stateKey := ""
			if isPrimary && !*storybook {
				stateKey = "main"
			}
			winTitle := "Pi Desktop"
			if *storybook {
				winTitle = "Pi Desktop — Storybook"
			}
			d.window = mygo.NewWindow(mygo.WindowOptions{
				Title: winTitle, Width: 1500, Height: 940, MinWidth: 960, MinHeight: 640,
				StateKey: stateKey, TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 40,
				AutoHideMenuBar: true, Content: ui.View(func(c *ui.Context) {
					if *animationBenchmark != "" {
						d.frameStarted = preciseMilliseconds()
					}
					if *storybook {
						d.storybookView(c)
					} else {
						d.view(c)
					}
					if d.frameObserved != nil {
						d.frameObserved()
					}
				}),
				BackgroundColor: background, Vibrancy: d.vibrancy(),
			})

			hubMu.Lock()
			windows[winID] = d
			hubMu.Unlock()

			d.window.OnFocus(func() {
				if !*fixture && d.client != nil {
					d.schedule(func() { d.refreshSessions(d.current()) })
				}
			})
			d.window.OnClosed(func() {
				for _, v := range d.views {
					d.disposeConversationWorkTabs(v)
				}
				d.closed.Store(true)
				if d.store != nil {
					d.store.flush()
				}
				hubMu.Lock()
				delete(windows, winID)
				hubMu.Unlock()
			})

			d.notify = func(title, body, id string) {
				if d.window == nil || d.window.IsFocused() {
					return
				}
				n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body, ID: id})
				n.OnClick(func() {
					d.window.Restore()
					d.window.Focus()
					for _, session := range d.sessions {
						if session.ID == id {
							d.openSession(session)
							break
						}
					}
				})
				_ = n.Show()
			}
			if !*fixture && d.client != nil {
				d.initialize()
			}
			return d
		}

		d := openWindow("", true)
		if *probe != "" {
			go runInstalledProbe(d, *probe, started)
		}
		if *benchmark != "" {
			go runUIBenchmark(d, *benchmark)
		}
		if *animationBenchmark != "" {
			go runAnimationBenchmark(d, *animationBenchmark)
		}
		if *capture != "" {
			path := *capture
			time.AfterFunc(700*time.Millisecond, func() {
				data, err := d.window.CapturePage()
				if err == nil {
					err = os.WriteFile(path, data, 0600)
				}
				if err != nil {
					log.Print("capture: ", err)
				}
				mygo.App.Quit()
			})
		}
	})
	mygo.App.Run()
}
