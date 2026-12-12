package main

import (
	"reflect"
	"testing"
)

func TestParseSets(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want map[string]string
		bad  bool
	}{
		{name: "none"},
		{name: "two", in: []string{"a=1", "b=x=y"}, want: map[string]string{"a": "1", "b": "x=y"}},
		{name: "empty value", in: []string{"a="}, want: map[string]string{"a": ""}},
		{name: "no equals", in: []string{"a"}, bad: true},
		{name: "no name", in: []string{"=1"}, bad: true},
		{name: "twice", in: []string{"a=1", "a=2"}, bad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseSets(tt.in)
			if (err != nil) != tt.bad {
				t.Fatalf("err = %v, want error %v", err, tt.bad)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
