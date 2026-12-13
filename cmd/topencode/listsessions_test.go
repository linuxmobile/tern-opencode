package main

import "testing"

func TestListSessionsCWD(t *testing.T) {
	cases := []struct {
		args []string
		want string
		ok   bool
	}{
		{[]string{"--list-sessions"}, ".", true},
		{[]string{"--list-sessions", "/tmp/ws"}, "/tmp/ws", true},
		{[]string{"--list-sessions=/tmp/ws"}, "/tmp/ws", true},
		{[]string{"--list-sessions", "--plain"}, ".", true},
		{[]string{"-c"}, "", false},
	}
	for _, tc := range cases {
		got, ok := listSessionsCWD(tc.args)
		if got != tc.want || ok != tc.ok {
			t.Errorf("listSessionsCWD(%v) = %q,%v want %q,%v", tc.args, got, ok, tc.want, tc.ok)
		}
	}
}
