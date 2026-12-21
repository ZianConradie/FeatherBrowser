package security

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateURLRejectsCredentialsWithoutDisclosingThem(t *testing.T) {
	for _, raw := range []string{"https://user:secret@example.com/", "https://user:secret@%zz/"} {
		_, err := ValidateURL(raw)
		if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("expected invalid URL, got %v", err)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("error discloses credentials")
		}
	}
}
