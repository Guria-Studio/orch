//go:build !production

package main

// devBuild is whether this binary is a development build: `wails3 dev` and
// `go run`/`go test` build without the production tag. Wails decides the same
// way whether it proxies to a Vite dev server (its internal/assetserver
// assetserver_dev.go is !production), so the relaxed CSP and the dev server
// come and go together, and no environment variable can relax a release.
const devBuild = true
