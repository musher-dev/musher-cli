package meta

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestOfflineWithItsFlagOnly(t *testing.T) {
	t.Parallel()

	cmd := OfflineWith(&cobra.Command{Use: "list"}, "local")
	cmd.Flags().Bool("local", false, "")

	if got := LifecycleOf(cmd); got != (Lifecycle{}) {
		t.Errorf("without the flag: %+v", got)
	}

	if err := cmd.Flags().Set("local", "true"); err != nil {
		t.Fatal(err)
	}

	if got := LifecycleOf(cmd); got != (Lifecycle{NoConfig: true, NoUpdates: true}) {
		t.Errorf("with the flag: %+v", got)
	}
}
