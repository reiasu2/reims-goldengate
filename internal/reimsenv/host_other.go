//go:build !windows

package reimsenv

import (
	"context"
	"errors"
)

func inspectHost(context.Context, *Host) {}

func PickPath(context.Context, PickRequest) (PickResult, error) {
	return PickResult{}, errors.New("native file and directory selection is only available on Windows")
}
