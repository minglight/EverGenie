// evergenie-ship 是發行者開發機上的上線程式（DEV-190）：做完的分支交進來，自動檢查、審查、上線、觀察，壞了自動退回。
// 內容都在 internal/ship；它不隨任何一個家啟動，也不在發行檔裡。
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/minglight/evergenie/packages/official/admin/internal/ship"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	os.Exit(ship.Main(ctx, os.Args[1:], self, os.Stdout, os.Stderr))
}
