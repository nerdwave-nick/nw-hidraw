//go:build !linux

package hidraw

import (
	"context"
	"errors"
)

// Enumerate is only supported on Linux.
func Enumerate() ([]Info, error) { return nil, errors.ErrUnsupported }

// Device is an opened hidraw node. It is only available on Linux.
type Device struct{}

// Open is only supported on Linux.
func Open(string, Options) (*Device, error) { return nil, errors.ErrUnsupported }

func (*Device) ReadReport(context.Context) ([]byte, error)       { return nil, errors.ErrUnsupported }
func (*Device) WriteReport(context.Context, []byte) (int, error) { return 0, errors.ErrUnsupported }
func (*Device) Close() error                                     { return nil }
