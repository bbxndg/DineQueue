package main

import (
	"os"
	"strings"
	"testing"
)

func TestProvisionQueueRequiresArgumentsBeforeConfig(t *testing.T) {
	args := []string{"db", "provision-queue", "--queue-id=10000000-0000-4000-8000-000000000099", "--confirm-database=review_test", "--restaurant-id=30000000-0000-4000-8000-000000000001", "--name=Second counter", "--prefix=B", "--host-id=20000000-0000-4000-8000-000000000003"}
	for _, flag := range []string{"restaurant-id", "name", "prefix", "host-id"} {
		t.Run(flag, func(t *testing.T) {
			before := os.Args
			t.Cleanup(func() { os.Args = before })
			os.Args = nil
			for _, arg := range args {
				if !strings.HasPrefix(arg, "--"+flag+"=") {
					os.Args = append(os.Args, arg)
				}
			}
			t.Setenv("APP_ENV", "invalid-review-sentinel")
			err := run()
			if err == nil || !strings.Contains(err.Error(), "--"+flag+" is required") {
				t.Fatalf("expected missing --%s before config, got %v", flag, err)
			}
		})
	}
}

func TestOtherCommandsRejectQueueProvisionFlags(t *testing.T) {
	for _, command := range []string{"provision-floor", "enable-seating"} {
		t.Run(command, func(t *testing.T) {
			before := os.Args
			t.Cleanup(func() { os.Args = before })
			os.Args = []string{"db", command, "--queue-id=10000000-0000-4000-8000-000000000001", "--confirm-database=review_test", "--prefix=B"}
			t.Setenv("APP_ENV", "invalid-review-sentinel")
			err := run()
			if err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
				t.Fatalf("irrelevant flag should be rejected, got %v", err)
			}
		})
	}
}
