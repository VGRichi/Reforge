package wildcard

import (
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"*.dll", "d3d11.dll", true},
		{"*.DLL", "D3D11.dll", true},
		{"*.dll", "d3d11.dll.bak", false},
		{"*win-x64.msi", "App-1.0-win-x64.msi", true},
		{"App-?.zip", "App-1.zip", true},
		{"App-?.zip", "App-12.zip", false},
		{"App-[0-9].zip", "App-7.zip", true},
		{"App-[0-9].zip", "App-x.zip", false},
		{"App-[xy].zip", "App-y.zip", true},
		{"[notaset.zip", "[notaset.zip", true},
		{"*", "", true},
		{"", "", true},
		{"", "a", false},
		{"*setup*", "PhotoCraft-Setup-x64.exe", true},
		{"*.tar.gz", "tool.tar.tar.gz", true},
		{"a*b*c", "aXbYbZc", true},
		{"a*b?c", "abXbYc", true},
		{"*[0-9].zip", "App-v1x.zip", false},
		{"*[0-9].zip", "App-v12.zip", true},
		{"**x", "abx", true},
		{"a*", "", false},
		{"[", "[", true},
		{"Tool [Beta]", "tool [beta]", true}, // a name matches itself, though [Beta] is a set too
		{"Tool [Beta]", "Tool b", true},
	}
	for _, tt := range tests {
		if got := Match(tt.pattern, tt.name); got != tt.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}

// Many stars that keep almost matching took exponential time before; now it's one pass.
func TestMatchManyStarsIsFast(t *testing.T) {
	name := strings.Repeat("a", 200)
	done := make(chan bool, 1)
	go func() { done <- Match(strings.Repeat("*a", 20)+"*b", name) }()
	select {
	case got := <-done:
		if got {
			t.Error("matched a name without b")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still matching after 5 seconds")
	}
}

func TestMatchPath(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{`bin\*`, "bin/x.dll", true},
		{`bin/*`, `bin\x.dll`, true},
		{`bin\*`, `bin\sub\x.dll`, true}, // * crosses folders, like PowerShell's -like
		{`config\*`, "bin/x.dll", false},
	}
	for _, tt := range tests {
		if got := MatchPath(tt.pattern, tt.path); got != tt.want {
			t.Errorf("MatchPath(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}
