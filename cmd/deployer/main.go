// Command deployer is the entry point for
//
//	go install github.com/MayR-Labs/deployer-go/cmd/deployer@latest
//
// which names the binary after this directory.
package main

import "github.com/MayR-Labs/deployer-go/cmd"

func main() {
	cmd.Execute()
}
