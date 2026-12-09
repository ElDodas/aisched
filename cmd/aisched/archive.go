package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/store"
	"github.com/spf13/cobra"
)

func archiveCommand(now func() time.Time, format *string) *cobra.Command {
	return &cobra.Command{
		Use: "archive", Short: "Archivar muestras antiguas y conservar los cambios de cuota",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if *format != "text" && *format != "json" {
				return fmt.Errorf("format must be text or json")
			}
			c, err := config.Load()
			if err != nil {
				return err
			}
			result, err := store.Archive(cmd.Context(), c.DB, now())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if *format == "json" {
				return json.NewEncoder(out).Encode(result)
			}
			if result.Moved == 0 {
				_, err = fmt.Fprintln(out, "0 muestras archivadas.")
			} else {
				_, err = fmt.Fprintf(out, "%d muestras archivadas entre %s y %s.\n",
					result.Moved, result.From.Format(time.RFC3339Nano), result.To.Format(time.RFC3339Nano))
			}
			return err
		},
	}
}
