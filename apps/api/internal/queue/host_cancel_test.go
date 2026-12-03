package queue

import "testing"

func TestParseHostCancelReason(t *testing.T) {
	for _, reason := range []string{"CUSTOMER_LEFT", "CUSTOMER_REQUEST", "QUEUE_CLEANUP"} {
		got, err := ParseHostCancelReason([]byte(`{"reasonCode":"` + reason + `"}`))
		if err != nil || got != reason {
			t.Fatal(got, err)
		}
	}
	for _, body := range []string{"", `null`, `[]`, `{}`, `{"reasonCode":null}`, `{"reasonCode":1}`, `{"reasonCode":"OTHER"}`, `{"reasonCode":"CUSTOMER_LEFT","actorId":"injected"}`, `{"reasonCode":"CUSTOMER_LEFT","reasonCode":"QUEUE_CLEANUP"}`, `{"reasonCode":"CUSTOMER_LEFT"} {}`} {
		if _, err := ParseHostCancelReason([]byte(body)); err == nil {
			t.Fatal("accepted malformed body", body)
		}
	}
}
