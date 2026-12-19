package main

import (
	"fmt"
	"os"
)

func main() {
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		runServe(args)
	case "gui":
		os.Exit(runGUI())
	case "fbtest":
		os.Exit(runFBTest())
	case "start": // headless: prints "ip port pin"
		st, err := startServer()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s %d %s\n", st.IP, st.Port, st.PIN)
	case "stop":
		stopServer()
	case "status":
		st := readState()
		if !st.Running {
			fmt.Println("stopped")
			os.Exit(3)
		}
		fmt.Printf("%s %d %s\n", st.IP, st.Port, st.PIN)
	default:
		fmt.Fprintln(os.Stderr, "usage: tenso [serve|gui|fbtest|start|stop|status]")
		os.Exit(2)
	}
}
