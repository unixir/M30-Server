package localai

import (
	"errors"
	"testing"
)

func TestRefused(t *testing.T) {
	var w waitErr
	if err := refused(500, `{"error":{"message":"image input is not supported - hint: mmproj"}}`, false); errors.As(err, &w) {
		t.Error("a picture the model can't read is tried again and again")
	}
	if err := refused(500, `{"error":{"message":"boom"}}`, false); !errors.As(err, &w) {
		t.Errorf("a passing problem isn't tried again: %v", err)
	}
}
