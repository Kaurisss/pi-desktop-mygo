package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func Launch(project, resources, userData string) *exec.Cmd {
	env := os.Environ()
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName += ".exe"
	}

	// 1. Explicit override for development or custom packaging.
	if entry := strings.TrimSpace(os.Getenv("PI_SIDECAR_ENTRY")); entry != "" {
		node := strings.TrimSpace(os.Getenv("PI_NODE_BIN"))
		if node == "" {
			node = nodeName
		}
		cmd := exec.Command(node, entry)
		cmd.Dir = project
		cmd.Env = env
		hideWindow(cmd)
		return cmd
	}

	// 2. Packaged runtime under resources/pi-sidecar.
	packagedEntry := filepath.Join(resources, "pi-sidecar", "dist", "index.js")
	if _, err := os.Stat(packagedEntry); err == nil {
		packagedNode := filepath.Join(resources, "runtime", "node", nodeName)
		node := nodeName
		if _, err := os.Stat(packagedNode); err == nil {
			node = packagedNode
		}
		cmd := exec.Command(node, packagedEntry)
		cmd.Dir = userData
		cmd.Env = without(env, "PATH")
		cmd.Env = append(cmd.Env, "PATH="+strings.Join([]string{
			filepath.Join(resources, "runtime", "git", "cmd"),
			filepath.Join(resources, "runtime", "node"),
			os.Getenv("PATH"),
		}, string(os.PathListSeparator)))
		hideWindow(cmd)
		return cmd
	}

	// 3. Development repo checkout: desktop/pi-sidecar/dist/index.js (or src/index.ts on Node 22+).
	entry := filepath.Join(project, "desktop", "pi-sidecar", "dist", "index.js")
	if _, err := os.Stat(entry); err != nil {
		alt := filepath.Join(project, "desktop", "pi-sidecar", "src", "index.ts")
		if _, altErr := os.Stat(alt); altErr == nil {
			entry = alt
		}
	}
	cmd := exec.Command(nodeName, entry)
	cmd.Dir = project
	cmd.Env = env
	hideWindow(cmd)
	return cmd
}

func environment(values ...string) []string {
	keys := make([]string, len(values))
	for i, value := range values {
		keys[i], _, _ = strings.Cut(value, "=")
	}
	return append(without(os.Environ(), keys...), values...)
}

func without(env []string, keys ...string) []string {
	result := make([]string, 0, len(env))
	for _, value := range env {
		key, _, _ := strings.Cut(value, "=")
		skip := false
		for _, excluded := range keys {
			if strings.EqualFold(key, excluded) {
				skip = true
				break
			}
		}
		if !skip {
			result = append(result, value)
		}
	}
	return result
}
