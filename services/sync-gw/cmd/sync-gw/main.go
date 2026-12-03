// Command sync-gw relays sync hints between devices. Ships in phase 3.
package main

import (
	"log/slog"
	"os"

	"github.com/snipwise/syncgw/internal/syncgw"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	log.Warn("sync-gw is a phase 3 component and has nothing to do yet",
		slog.String("version", version),
		slog.Any("detail", syncgw.ErrNotImplemented))
}
