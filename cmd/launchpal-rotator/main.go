// launchpal-rotator runs one check for the current user. No path or scope
// arguments are accepted from the LaunchAgent.
package main

import (
	"fmt"
	"os"

	"launchpal/internal/rotation"
)

func main() {
	if len(os.Args) != 1 || os.Getuid() == 0 || os.Geteuid() != os.Getuid() {
		fmt.Fprintln(os.Stderr, "expected a non-root user and no arguments")
		os.Exit(2)
	}
	if err := rotation.NewUser().Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
