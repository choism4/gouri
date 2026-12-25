// Command upgrade is an application whose page counts its visits in localStorage and in IndexedDB. run.sh builds it with
// v0.5.0 and with this tree: the second must go on where the first stopped, or an update loses what the users of an
// application have.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

//go:embed page
var files embed.FS

func main() {
	runtime.LockOSThread()
	pages, err := fs.Sub(files, "page")
	if err != nil {
		panic(err)
	}
	var cfg core.Config
	cfg.ProductName, cfg.Version, cfg.Identifier = "Upgrade", "1.0.0", os.Getenv("UPGRADE_IDENTIFIER")
	cfg.App.Windows = []core.WindowOptions{{Label: "main", Width: 400, Height: 300}}

	router := ipc.NewRouter()
	seen := make(chan json.RawMessage, 1)
	router.Bind("seen", func(_ context.Context, args json.RawMessage) (any, error) {
		seen <- args
		return nil, nil
	})
	app, err := gourirt.NewApp(
		gourirt.WithIPCPolicy(ipc.AllowAll()),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
		}),
		gourirt.WithAssetProvider("gouri", protocol.NewFSAssetProvider(pages)))
	if err != nil {
		panic(err)
	}
	if err := app.Configure(cfg); err != nil {
		panic(err)
	}
	ended := make(chan int, 1)
	go func() {
		select {
		case what := <-seen:
			fmt.Printf("SEEN %s\n", what)
			time.Sleep(time.Second)
			ended <- 0
		case <-time.After(40 * time.Second):
			fmt.Println("the page said nothing")
			ended <- 1
		}
		app.Quit()
	}()
	if err := app.Run(); err != nil {
		fmt.Println("run:", err)
		os.Exit(1)
	}
	os.Exit(<-ended)
}
