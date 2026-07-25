package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseArchiveName(t *testing.T) {
	tests := []struct {
		name   string
		goos   string
		goarch string
		goarm  string
		want   string
	}{
		{name: "macOS ARM64", goos: "darwin", goarch: "arm64", want: "unimail-client_darwin_arm64.tar.gz"},
		{name: "Linux ARMv7", goos: "linux", goarch: "arm", goarm: "7", want: "unimail-client_linux_armv7.tar.gz"},
		{name: "Windows AMD64", goos: "windows", goarch: "amd64", want: "unimail-client_windows_amd64.zip"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := releaseArchiveName(test.goos, test.goarch, test.goarm); got != test.want {
				t.Fatalf("releaseArchiveName() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestExtractReleaseBinary(t *testing.T) {
	binaryData := []byte("new executable")

	t.Run("tar.gz", func(t *testing.T) {
		archiveData := makeTarGzArchive(t, "unimail-client", binaryData)
		got, err := extractReleaseBinary("unimail-client_linux_amd64.tar.gz", archiveData)
		if err != nil {
			t.Fatalf("extractReleaseBinary() error = %v", err)
		}
		if !bytes.Equal(got, binaryData) {
			t.Fatalf("extractReleaseBinary() = %q, want %q", got, binaryData)
		}
	})

	t.Run("zip", func(t *testing.T) {
		archiveData := makeZipArchive(t, "unimail-client.exe", binaryData)
		got, err := extractReleaseBinary("unimail-client_windows_amd64.zip", archiveData)
		if err != nil {
			t.Fatalf("extractReleaseBinary() error = %v", err)
		}
		if !bytes.Equal(got, binaryData) {
			t.Fatalf("extractReleaseBinary() = %q, want %q", got, binaryData)
		}
	})
}

func TestReplaceExecutable(t *testing.T) {
	executablePath := filepath.Join(t.TempDir(), "unimail-client")
	if err := os.WriteFile(executablePath, []byte("old executable"), 0o755); err != nil {
		t.Fatal(err)
	}

	want := []byte("new executable")
	if err := replaceExecutable(executablePath, want); err != nil {
		t.Fatalf("replaceExecutable() error = %v", err)
	}
	got, err := os.ReadFile(executablePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("updated executable = %q, want %q", got, want)
	}
	info, err := os.Stat(executablePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("updated executable mode = %o, want 755", info.Mode().Perm())
	}
}

func makeTarGzArchive(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func makeZipArchive(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipWriter := zip.NewWriter(&buffer)
	file, err := zipWriter.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
