package main

import "testing"

func TestEmailWorkerEnabled(t *testing.T) {
	for _, tc := range []struct {
		value   string
		want    bool
		invalid bool
	}{
		{value: ""},
		{value: "false"},
		{value: "true", want: true},
		{value: " true ", want: true},
		{value: "FALSE"},
		{value: "enabled", invalid: true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			got, err := emailWorkerEnabled(tc.value)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("emailWorkerEnabled(%q) = %v, %v", tc.value, got, err)
			}
		})
	}
}
