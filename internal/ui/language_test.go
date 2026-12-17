package ui

import (
	"os"
	"testing"

	"github.com/amlun/sweep/internal/i18n"
)

func TestMain(m *testing.M) {
	// Existing UI tests address controls by their Chinese labels.
	i18n.Set(i18n.Chinese)
	os.Exit(m.Run())
}
