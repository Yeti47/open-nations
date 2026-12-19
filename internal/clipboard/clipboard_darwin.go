package clipboard

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// Read returns the clipboard's text.
func Read() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pbpaste").Output()
	if err != nil {
		return "", fmt.Errorf("clipboard: pbpaste: %w", err)
	}
	return string(out), nil
}
