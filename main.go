package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"runtime/pprof"

	"gioui.org/app"

	lensm "loov.dev/lensm/internal/app"
	"loov.dev/lensm/internal/mcp"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(mcp.RunCommand(os.Args[2:]))
	}

	cpuprofile := flag.String("cpuprofile", "", "enable cpu profiling")
	defaults := lensm.DefaultAppSettings()
	textSize := flag.Int("text-size", defaults.TextSize, "default font size")
	filter := flag.String("filter", "", "filter the functions by regexp")
	watch := flag.Bool("watch", false, "auto reload executable, or rebuild a package on change")
	context := flag.Int("context", 3, "source line context")
	comments := flag.String("comments", "", "comments sidecar path")
	font := flag.String("font", "", "user font")
	profilePath := flag.String("profile", "", "pprof profile of the binary to show")

	flag.Parse()
	exePath := flag.Arg(0)
	explicitTextSize := false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "text-size":
			explicitTextSize = true
		}
	})

	if flag.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "lensm [exePath | packageDir]")
		flag.Usage()
		os.Exit(2)
	}

	windows, err := lensm.Open(lensm.FileUIConfig{
		Path: exePath, Watch: *watch, Context: *context, CommentsPath: *comments, ProfilePath: *profilePath,
	}, *font, *filter, *textSize, explicitTextSize)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	go func() {
		profile(*cpuprofile, windows.Wait)
		os.Exit(0)
	}()

	// This starts Gio main.
	app.Main()
}

func profile(cpuprofile string, fn func()) {
	if cpuprofile != "" {
		f, err := os.Create(cpuprofile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	fn()
}
