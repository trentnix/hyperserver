// Command blog-maintenance creates and verifies archives offline.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/trentnix/hyperserver/config"
	"github.com/trentnix/hyperserver/internal/backup"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run loads live configuration for backup. Verification uses only the archive.
func run(ctx context.Context, args []string) error {
	const usage = "usage: blog-maintenance backup ARCHIVE | verify ARCHIVE"
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch {
	case args[0] == "backup" && len(args) == 2:
		cfg, configPath, err := config.GetConfigWithPath()
		if err != nil {
			return err
		}
		if err := backup.Create(ctx, cfg, configPath, args[1]); err != nil {
			return err
		}
		fmt.Println("Backup complete. Store it privately. Configuration files are unchanged. Save environment overrides separately.")
	case args[0] == "verify" && len(args) == 2:
		if err := backup.Verify(ctx, args[1]); err != nil {
			return err
		}
		fmt.Println("Backup verified. Checksums detect corruption, not a forged archive.")
	default:
		return errors.New(usage)
	}
	return nil
}
