package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The desktop app (desktop/) is released on the same tags as the CLI: the
// release-desktop workflow attaches its DMG to the release goreleaser made.
// The app's update notice reads the same API with the same rules (once a day,
// DisableEnv turns it off, nothing about the user is sent), keeping only the
// releases that carry a DMG, in a cache file of its own.

// DesktopAssetPrefix starts the name of a tag's desktop DMG:
// orch-desktop_<tag>_macos_universal.dmg, or
// orch-desktop_<tag>_macos_universal_UNSIGNED.dmg before the app is signed.
func DesktopAssetPrefix(tag string) string { return "orch-desktop_" + tag + "_macos" }

// IsDesktopAsset reports whether asset is tag's desktop DMG.
func IsDesktopAsset(tag, asset string) bool {
	return strings.HasPrefix(asset, DesktopAssetPrefix(tag)+"_") && strings.HasSuffix(asset, ".dmg")
}

// DesktopReleases lists the published releases that carry the desktop DMG,
// newest first.
func (c Client) DesktopReleases(ctx context.Context) ([]Release, error) {
	body, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	return parseReleasesWith(body, IsDesktopAsset)
}

// DesktopCachePath is where the app's checks are remembered:
// ~/.orch/desktop-update-check.json, beside the CLI's.
func DesktopCachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".orch", "desktop-update-check.json"), nil
}

// CheckDesktop is Check for the desktop app's releases.
func CheckDesktop(ctx context.Context, c Client, path string, now time.Time) ([]Release, error) {
	return check(ctx, c.DesktopReleases, path, now)
}
