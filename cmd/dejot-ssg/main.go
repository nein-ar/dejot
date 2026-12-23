// Command dejot-ssg builds a static site from Djot sources.
package main

import "github.com/nein-ar/dejot/cli"

func main() {
	cli.Program{Name: "dejot-ssg", Usage: "build a static site from Djot", Config: "ssg.toml"}.Main()
}
