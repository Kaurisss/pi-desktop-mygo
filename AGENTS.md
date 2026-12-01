# Repository Guidelines

## Project Structure

Pi Desktop is a Windows app with a Go/MyGo interface and a TypeScript Sidecar that hosts the Pi SDK.

- `desktop/native/` contains the UI, desktop state, and Go tests. Shared packages under `internal/` handle the bridge, model, content, and workspace operations. Embedded icons live in `assets/icons/`.
- `desktop/pi-sidecar/src/` contains the JSONL bridge entry point, request router, and protocol types.
- `docs/handoff.md` records architecture and integration details. Release builds go to `output/native/`.

## Build and Development

Use Windows with PowerShell 7, Go 1.27.3 or later, and Node.js 22 or later. Run these commands from the repository root. To install Sidecar dependencies separately, run `npm --prefix desktop/pi-sidecar ci`.

- `npm --prefix desktop run dev` launches the app and builds the Sidecar if `dist/index.js` is missing.
- `npm --prefix desktop run sidecar:build` compiles the Sidecar into `dist/`.
- `npm --prefix desktop test` runs `go vet` and the Go test suite.
- `npm --prefix desktop run storybook` opens the native component previews.
- `npm --prefix desktop run build` produces `output/native/PiDesktop.exe`.

## Coding Style

Run `gofmt` on changed Go files. Follow the Sidecar's tab indentation, strict TypeScript settings, and `.js` import suffixes for local modules. Reuse existing MyGo components and embedded icons. Keep TypeScript protocol fields and Go JSON tags aligned. Send Sidecar diagnostics to stderr so stdout stays valid JSONL.

## Testing

Place Go tests next to the code in `*_test.go` files and name them `Test<Behavior>`. Use the MyGo tester for UI interactions and temporary directories with an offline provider for bridge tests. After changing TypeScript, rebuild the Sidecar before launching the app or running bridge tests. Run bridge tests without cached results with `go -C desktop/native test -count=1 -run 'TestPiSidecar' .`.

## Commits and Pull Requests

Follow the short, scoped subjects in Git history, such as `feat(native): 新增会话树导航与斜杠命令支持`. In pull requests, summarize the behavior change and the checks you ran. Link related issues when available and include screenshots for visible UI changes. Keep local Pi credentials, session data, and generated outputs out of commits.
