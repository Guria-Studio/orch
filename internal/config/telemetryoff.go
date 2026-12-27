package config

import (
	"os"
	"path/filepath"
)

// TelemetryOff reports whether a project that paths is in has turned telemetry
// off: the one paths names, or any in a folder above it, so that a command run
// in a subfolder of a project keeps its enabled: false. An error is a config
// that cannot be read, and so may say off.
func TelemetryOff(paths Paths) (bool, error) {
	res, err := Load(paths.ConfigYAML, paths.Root)
	if err != nil || res.Config.Telemetry.Off {
		return res.Config.Telemetry.Off, err
	}
	dirs := []string{paths.Root}
	// A folder reached through a symlink is also inside where it really is.
	if real, err := filepath.EvalSymlinks(paths.Root); err == nil && real != paths.Root {
		dirs = append(dirs, real)
	}
	for _, dir := range dirs {
		for {
			project := worktreeProject(dir)
			path := filepath.Join(project, ".orchestrator", "config.yaml")
			if exists(path) || exists(filepath.Join(project, "dashboard.yaml")) {
				res, err := Load(path, project)
				if err != nil || res.Config.Telemetry.Off {
					return res.Config.Telemetry.Off, err
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return false, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
