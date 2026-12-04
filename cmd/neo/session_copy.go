package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/owainlewis/neo/internal/session"
)

func runFork(ctx context.Context, args []string, streams stdio) int {
	turn := 0
	switch {
	case len(args) == 1:
	case len(args) == 3 && args[1] == "--at":
		n, err := strconv.Atoi(args[2])
		if err != nil || n <= 0 {
			fmt.Fprintln(streams.err, "fork: --at must be a positive turn number")
			return 2
		}
		turn = n
	default:
		fmt.Fprintln(streams.err, "usage: neo fork <id> [--at <turn>]")
		return 2
	}
	store, ok := loadSessionStore(streams.err)
	if !ok {
		return 1
	}
	id, err := store.Fork(ctx, args[0], turn)
	if err != nil {
		fmt.Fprintf(streams.err, "fork: %v\n", err)
		return 1
	}
	if _, err := fmt.Fprintln(streams.out, id); err != nil {
		fmt.Fprintf(streams.err, "fork: write id: %v\n", err)
		return 1
	}
	return 0
}

func runExport(ctx context.Context, args []string, streams stdio) int {
	if len(args) != 1 {
		fmt.Fprintln(streams.err, "usage: neo export <id>")
		return 2
	}
	store, ok := loadSessionStore(streams.err)
	if !ok {
		return 1
	}
	sess, err := store.Load(ctx, args[0])
	if err == nil {
		err = session.WriteMarkdown(streams.out, sess)
	}
	if err != nil {
		fmt.Fprintf(streams.err, "export: %v\n", err)
		return 1
	}
	return 0
}
