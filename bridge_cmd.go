package main

import (
	"context"
	"errors"
	"flag"

	"github.com/itokun99/prabu/internal/bridge"
)

func init() { bridge.Version = version }

func runBridge(ctx context.Context, args []string, streams cliStreams) error {
	flags := newFlagSet("bridge", streams)
	var home string
	flags.StringVar(&home, "home", "", "home directory of the OMO RPC host")
	if err := parseFlags(flags, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	home, err := resolveHome(home)
	if err != nil {
		return err
	}
	return bridge.ServeMCP(ctx, streams.in, streams.out, home)
}
