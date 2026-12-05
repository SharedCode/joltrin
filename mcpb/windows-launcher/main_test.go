package main

import "testing"

func TestBinarySuffix(t *testing.T) {
	tests := []struct {
		name, nativeArch, processArch, want string
		wantErr                             bool
	}{
		{name: "native ARM overrides emulation", nativeArch: "ARM64", processArch: "AMD64", want: "arm64"},
		{name: "native x64", nativeArch: "", processArch: "AMD64", want: "amd64"},
		{name: "unsupported architecture", nativeArch: "MIPS", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := binarySuffix(tt.nativeArch, tt.processArch)
			if (err != nil) != tt.wantErr {
				t.Fatalf("binarySuffix() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("binarySuffix() = %q, want %q", got, tt.want)
			}
		})
	}
}
