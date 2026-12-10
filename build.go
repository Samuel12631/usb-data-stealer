//go:build ignore
// +build ignore

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func main() {
	version := "1.0.0"
	commit := "dev"
	buildTime := "now"

	ldflags := fmt.Sprintf("-s -w -X main.Version=%s -X main.BuildTime=%s -X main.GitCommit=%s",
		version, buildTime, commit)

	targets := []struct {
		goos   string
		goarch string
		ext    string
		ldflag string
	}{
		{"windows", "amd64", ".exe", ldflags + " -H=windowsgui"},
		{"linux", "amd64", "", ldflags},
		{"darwin", "amd64", "", ldflags},
		{"darwin", "arm64", "", ldflags},
	}

	for _, t := range targets {
		output := fmt.Sprintf("dist/usb-collector-%s-%s%s", t.goos, t.goarch, t.ext)
		fmt.Printf("Building %s...\n", output)

		cmd := exec.Command("go", "build", "-o", output, "-ldflags", t.ldflag, ".")
		cmd.Env = append(os.Environ(), "GOOS="+t.goos, "GOARCH="+t.goarch, "CGO_ENABLED=1")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		if err := cmd.Run(); err != nil {
			fmt.Printf("Failed to build %s: %v\n", output, err)
			os.Exit(1)
		}
	}

	fmt.Println("\nAll builds completed!")
	fmt.Println("Binaries in ./dist/")
}