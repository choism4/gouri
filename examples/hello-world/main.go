package main

import (
	"context"
	"embed"
	"log"

	"github.com/choism4/gouri/pkg/gouri"
)

//go:embed all:dist gouri*.conf.json all:capabilities
var assets embed.FS

type GreetArgs struct {
	Name string `json:"name"`
}

func main() {
	app, err := gouri.New(gouri.Options{Assets: assets})
	if err != nil {
		log.Fatal(err)
	}
	gouri.HandleValue(app, "greet", func(_ context.Context, a GreetArgs) string {
		return "Hello, " + a.Name + " from Pure Go!"
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
