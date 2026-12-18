# frontend/dist

`vite build` writes the window's page into `app/` (gitignored); `main.go`
embeds this directory. This file is tracked so the embed compiles, and the Go
tests run, before the frontend is built: without a build the window is blank,
nothing fails. `wails3 dev` and `wails3 task package` build it.
