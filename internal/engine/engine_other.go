//go:build !unix

package engine

import (
	"context"
	"errors"
)

const (
	NamePrefix = "transitloom-engine-"
	PortFile   = "port"
)

var errUnsupported = errors.New("engines run on Linux and macOS only")

type Engines struct{ Motis, ReleasesDir, Self string }

func (Engines) Import(context.Context, string) error { return errUnsupported }
func (Engines) Start(string) (string, error)         { return "", errUnsupported }
func (Engines) Run(context.Context, string) error    { return errUnsupported }
func (Engines) Stop(string) error                    { return errUnsupported }
func (Engines) List() ([]string, error)              { return nil, errUnsupported }
