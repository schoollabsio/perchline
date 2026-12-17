package main

import "testing"

func TestListenAddr(t *testing.T) {
	cases := []struct {
		bind, port, want string
	}{
		{":", "8080", ":8080"},
		{"", "8080", ":8080"},
		{"127.0.0.1", "8794", "127.0.0.1:8794"},
		{"0.0.0.0", "8080", "0.0.0.0:8080"},
	}
	for _, c := range cases {
		if got := listenAddr(c.bind, c.port); got != c.want {
			t.Errorf("listenAddr(%q, %q) = %q, want %q", c.bind, c.port, got, c.want)
		}
	}
}
