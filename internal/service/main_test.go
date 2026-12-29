package service_test

import (
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/musher-dev/musher-cli/internal/service"
)

// playsRole makes this program one that a test starts, and says which.
const playsRole = "TEST_ROLE"

const (
	// roleHidden and roleOpen are looked into, by the test of Hide.
	roleHidden = "hidden"
	roleOpen   = "open"
	// roleAttended has the terminal, in the tests of Attend.
	roleAttended = "attended"
)

func TestMain(m *testing.M) {
	switch os.Getenv(playsRole) {
	case roleHidden:
		if err := service.Hide(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}

		fallthrough
	case roleOpen:
		fmt.Println("ready")

		_, _ = io.Copy(io.Discard, os.Stdin)
	case roleAttended:
		os.Exit(attended())
	default:
		os.Exit(m.Run())
	}
}
