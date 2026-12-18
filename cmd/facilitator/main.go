package main

import (
	"fmt"
	"os"
	"syscall"

	"ai-facilitator/internal/core"
	"ai-facilitator/internal/eval"
	"ai-facilitator/internal/facilitator"
)

func main() {
	syscall.Umask(0o077)
	defer func() {
		if r := recover(); r != nil {
			if msg, ok := r.(core.Failure); ok {
				fmt.Fprintln(os.Stderr, msg)
				os.Exit(1)
			}
			panic(r)
		}
	}()
	args := os.Args[1:]
	core.Require(len(args) > 0, "facilitator replay | telegram | evaluate")
	switch args[0] {
	case "telegram":
		facilitator.TelegramCommand(args[1:])
	case "evaluate":
		core.Require(len(args) == 2 && core.One(args[1], "fixture", "real", "compare", "compare-real"), "evaluate fixture|real|compare|compare-real")
		if core.One(args[1], "compare", "compare-real") {
			eval.CompareContexts(args[1] == "compare-real")
		} else {
			eval.Evaluate(args[1] == "real", "reports")
		}
	case "replay":
		facilitator.ReplayCommand(args[1:])
	default:
		core.Require(false, "Неизвестная команда")
	}
}
