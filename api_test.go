package main

import (
	"errors"
	"testing"
)

func TestRconHint(t *testing.T) {
	cases := map[string]string{
		"rcon: authentication failed":                         "wrong RCON password",
		"dial tcp 1.2.3.4:27015: connectex: actively refused": "cannot reach 1.2.3.4:27015: check the IP and port, and that the server is running",
		"dial tcp 1.2.3.4:27015: i/o timeout":                 "cannot reach 1.2.3.4:27015: check the IP and port, and that the server is running",
		"something else":                                      "rcon: something else",
	}
	for in, want := range cases {
		if got := rconHint(errors.New(in), "1.2.3.4:27015"); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestIsPanelEchoHidesInternalCommands(t *testing.T) {
	for _, cmd := range []string{"status", "nextlevel", "echo cs2-watch"} {
		if !isPanelEcho(`rcon from "1.2.3.4:1": command "`+cmd+`"`, "") {
			t.Errorf("%q should be hidden", cmd)
		}
	}
	if isPanelEcho(`rcon from "1.2.3.4:1": command "mp_restartgame 1"`, "") {
		t.Error("operator commands must stay visible")
	}
}
