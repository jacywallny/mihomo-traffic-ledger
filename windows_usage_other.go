//go:build !windows || (!amd64 && !arm64)

package main

import "context"

func readWindowsClashUsage(context.Context, int64, int64, bool) (windowsClashUsage, error) {
	return windowsClashUsage{}, errWindowsUsageUnavailable
}
