// Command tealgokit takes an Algorand project from source to tested contracts,
// with the commands and the project file of AlgoKit. See docs/KIT.md.
package main

import (
	"os"

	"github.com/AlgoNode/tealgo/kit/internal/command"
)

func main() {
	os.Exit(command.Run(os.Args[1:], os.Stdout, os.Stderr))
}
