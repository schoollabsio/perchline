package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestListenAddr(t *testing.T) {
	cases := []struct {
		name       string
		bind, port string
		want       string
	}{
		// An absent bind means loopback: the flag default, PERCHLINE_BIND="" and a
		// caller that passes nothing all resolve to the safe default.
		{"no bind host", "", "8080", "127.0.0.1:8080"},
		{"explicit loopback", "127.0.0.1", "8794", "127.0.0.1:8794"},
		// An explicit non-loopback bind still works: operators who need a reachable
		// API have to be able to ask for one.
		{"all interfaces", ":", "8080", "[::]:8080"},
		{"wildcard address", "0.0.0.0", "8080", "0.0.0.0:8080"},
		// An IPv6 literal is bracketed, so every case produces a valid listen address.
		{"ipv6 wildcard", "::", "8080", "[::]:8080"},
		{"ipv6 loopback", "::1", "8080", "[::1]:8080"},
		// A port is always present, so the bare ":port" form is never produced.
		{"no port", "127.0.0.1", "", "127.0.0.1:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := listenAddr(c.bind, c.port); got != c.want {
				t.Errorf("listenAddr(%q, %q) = %q, want %q", c.bind, c.port, got, c.want)
			}
		})
	}
}

func TestListenAddrDefaultIsLoopback(t *testing.T) {
	// The flag default must be loopback-only. A bare ":" maps to every interface,
	// which is the exposure this change closes.
	got := listenAddr(defaultBindHost, defaultPort)
	if got != "127.0.0.1:8080" {
		t.Fatalf("listenAddr(default) = %q, want %q", got, "127.0.0.1:8080")
	}
}

func TestIsLoopbackHost(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true},
		{"localhost", true},
		{"::1", true},
		{"[::1]", true},
		{"LOCALHOST", true},
		{" 127.0.0.1 ", true},
		// The bare ":port" form binds every interface, and so do the wildcard
		// addresses.
		{"", false},
		{":", false},
		{"::", false},
		{"0.0.0.0", false},
		{"192.168.1.10", false},
		{"example.com", false},
	}
	for _, c := range cases {
		if got := isLoopbackHost(c.host); got != c.want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", c.host, got, c.want)
		}
	}
}

func TestHostPart(t *testing.T) {
	cases := []struct {
		addr, want string
	}{
		{"127.0.0.1:8080", "127.0.0.1"},
		{":8080", ""},
		{"0.0.0.0:80", "0.0.0.0"},
		// An IPv6 literal carries its own colons: the port is the last one, and the
		// brackets are not part of the host.
		{"[::1]:8080", "::1"},
		{"[::]:8080", "::"},
		{"[0.0.0.0]:8080", "0.0.0.0"},
		{"localhost", "localhost"},
	}
	for _, c := range cases {
		if got := hostPart(c.addr); got != c.want {
			t.Errorf("hostPart(%q) = %q, want %q", c.addr, got, c.want)
		}
	}
}

func TestWarnIfExposed(t *testing.T) {
	cases := []struct {
		name  string
		addr  string
		warns bool
	}{
		{"loopback stays quiet", "127.0.0.1:8080", false},
		{"ipv6 loopback stays quiet", "[::1]:8080", false},
		{"wildcard address warns", "0.0.0.0:8080", true},
		{"ipv6 wildcard warns", "[::]:8080", true},
		{"routable address warns", "192.168.1.10:8080", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			warnIfExposed(c.addr, &buf)
			if c.warns {
				out := buf.String()
				if out == "" {
					t.Fatalf("warnIfExposed(%q) wrote nothing, want a warning", c.addr)
				}
				if !strings.Contains(out, "WARNING") {
					t.Errorf("warnIfExposed(%q) output = %q, want it to say WARNING", c.addr, out)
				}
				// The warning must name the host the operator actually asked for.
				if h := hostPart(c.addr); h != "" && !strings.Contains(out, h) {
					t.Errorf("warnIfExposed(%q) output = %q, want it to name %q", c.addr, out, h)
				}
				if !strings.Contains(out, "reverse proxy") {
					t.Errorf("warnIfExposed(%q) output = %q, want it to point at a TLS-terminating reverse proxy", c.addr, out)
				}
				return
			}
			if buf.Len() != 0 {
				t.Errorf("warnIfExposed(%q) wrote %q, want silence on loopback", c.addr, buf.String())
			}
		})
	}
}

func TestWarnIfExposedNeverPrintsTheToken(t *testing.T) {
	// The warning goes to stderr, which is the serve log: it must never carry the
	// credential.
	var buf bytes.Buffer
	warnIfExposed("0.0.0.0:8080", &buf)
	if strings.Contains(buf.String(), "api-token") && strings.Contains(buf.String(), "=") {
		t.Errorf("warnIfExposed output looks like it leaked the token: %q", buf.String())
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "PERCHLINE_API_TOKEN=") {
			t.Errorf("warning leaked the token env assignment: %q", line)
		}
	}
}
