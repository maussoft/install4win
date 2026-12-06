// Command genicon renders the application icon, winres/icon.svg, with
// Inkscape into the PNG files that go-winres puts in the executable.
//
// Run from the repository root (needs inkscape):
//
//	go run ./tools/genicon
package main

import (
	"fmt"
	"log"
	"os/exec"
)

const svg = "winres/icon.svg"

func main() {
	for _, size := range []int{256, 48, 32, 24, 20, 16} {
		out := fmt.Sprintf("winres/icon%d.png", size)
		if size == 256 {
			out = "winres/icon.png"
		}
		px := fmt.Sprint(size)
		cmd := exec.Command("inkscape", svg, "--export-type=png", "--export-filename="+out, "-w", px, "-h", px)
		if b, err := cmd.CombinedOutput(); err != nil {
			log.Fatalf("inkscape: %v\n%s", err, b)
		}
	}
}
