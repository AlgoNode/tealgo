package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/AlgoNode/tealgo/internal/get"
)

// copies runs tealgo get in the module around the current directory.
func copies(args []string, out, stderr io.Writer) int {
	var from, packages []string
	set := flag.NewFlagSet("get", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	list := set.Bool("list", false, "")
	set.Func("from", "", func(value string) error {
		from = append(from, value)
		return nil
	})
	err := set.Parse(args)
	for err == nil && set.NArg() > 0 {
		packages = append(packages, set.Arg(0))
		err = set.Parse(set.Args()[1:])
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(out, usage)
		return 0
	}
	switch {
	case err != nil:
	case *list && len(packages)+len(from) > 0:
		err = errors.New("-list takes nothing else")
	case !*list && len(packages) == 0:
		err = errors.New("name a package, such as tealgo.dev/x/ratelimit")
	}
	if err != nil {
		fmt.Fprintf(stderr, "%v\n%s\n", err, usage)
		return 2
	}
	if *list {
		err = get.List(".", out)
	} else {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = get.Get(ctx, ".", packages, from, out)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
