package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"

	unimail "github.com/unimails/unimail-go-sdk"
)

var VERSION = "0.3.0"
var INSTALL_METHOD = "direct"

const defaultRepo = "unimails/unimail-client"

type cliOptions struct {
	key       string
	route     string
	from      string
	nickname  string
	receivers []string
	cc        string
	bcc       string
	subject   string
	txt       string
	html      string
	files     []string
}

type stringList []string

func (l *stringList) String() string {
	if l == nil {
		return ""
	}
	return strings.Join(*l, ",")
}

func (l *stringList) Set(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return errors.New("value cannot be empty")
	}
	*l = append(*l, v)
	return nil
}

type releaseInfo struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func main() {
	if len(os.Args) == 1 {
		usage()
		return
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-v", "-V", "--version":
			printVersion()
			return
		case "update":
			if err := checkForUpdate(defaultRepo); err != nil {
				fmt.Fprintf(os.Stderr, "update check failed: %v\n", err)
				os.Exit(1)
			}
			return
		case "upgrade":
			if err := upgradeToLatest(defaultRepo); err != nil {
				fmt.Fprintf(os.Stderr, "upgrade failed: %v\n", err)
				os.Exit(1)
			}
			return
		}
	}

	opts, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	req, err := buildRequest(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid arguments: %v\n", err)
		os.Exit(2)
	}

	client := unimail.New(opts.key)
	result := client.SendEmail(req)
	if !result.IsSucess() {
		fmt.Fprintf(os.Stderr, "send failed: code=%d msg=%s\n", result.Code, result.Msg)
		os.Exit(1)
	}

	fmt.Printf("send success: code=%d msg=%s\n", result.Code, result.Msg)
}

func parseArgs(args []string) (cliOptions, error) {
	var opts cliOptions

	for _, raw := range args {
		if raw == "-h" || raw == "--help" {
			usage()
			os.Exit(0)
		}
	}

	fs := flag.NewFlagSet("unimail-client", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	fs.Usage = usage

	var receivers stringList
	var files stringList

	defaultKey := strings.TrimSpace(os.Getenv("UNIMAIL_KEY"))

	fs.StringVar(&opts.key, "k", defaultKey, "Unimail API key (default from env UNIMAIL_KEY)")
	fs.StringVar(&opts.key, "key", defaultKey, "Unimail API key (default from env UNIMAIL_KEY)")

	fs.StringVar(&opts.from, "f", "", "sender email address (optional)")
	fs.StringVar(&opts.from, "from", "", "sender email address (optional)")
	fs.StringVar(&opts.nickname, "n", "", "sender display name (optional)")
	fs.StringVar(&opts.nickname, "nickname", "", "sender display name (optional)")

	fs.Var(&receivers, "r", "receiver email, repeat for multiple receivers")
	fs.Var(&receivers, "receiver", "receiver email, repeat for multiple receivers")

	fs.StringVar(&opts.cc, "c", "", "cc emails (comma-separated)")
	fs.StringVar(&opts.cc, "cc", "", "cc emails (comma-separated)")

	fs.StringVar(&opts.bcc, "b", "", "bcc emails (comma-separated)")
	fs.StringVar(&opts.bcc, "bb", "", "bcc emails (comma-separated)")
	fs.StringVar(&opts.bcc, "bcc", "", "bcc emails (comma-separated)")

	fs.StringVar(&opts.subject, "s", "", "mail subject")
	fs.StringVar(&opts.subject, "subject", "", "mail subject")

	fs.StringVar(&opts.txt, "t", "", "plain text content")
	fs.StringVar(&opts.txt, "txt", "", "plain text content")

	fs.StringVar(&opts.html, "H", "", "html content (short flag -H)")
	fs.StringVar(&opts.html, "html", "", "html content")

	fs.StringVar(&opts.route, "route", "", "route for the request")

	fs.Var(&files, "file", "attachment pair list: name;path or name;path;name2;path2")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage()
			os.Exit(0)
		}
		return opts, err
	}

	opts.receivers = receivers
	opts.files = files

	if strings.TrimSpace(opts.key) == "" {
		return opts, errors.New("missing key: set UNIMAIL_KEY or provide -k/--key")
	}

	return opts, nil
}

func buildRequest(opts cliOptions) (unimail.UnimailReq, error) {
	req := unimail.UnimailReq{
		From:        strings.TrimSpace(opts.from),
		Nickname:    strings.TrimSpace(opts.nickname),
		Receivers:   opts.receivers,
		Cc:          strings.TrimSpace(opts.cc),
		Bcc:         strings.TrimSpace(opts.bcc),
		Subject:     strings.TrimSpace(opts.subject),
		TxtContent:  opts.txt,
		HtmlContent: opts.html,
		Route:       strings.TrimSpace(opts.route),
	}

	if len(req.Receivers) == 0 {
		return req, errors.New("at least one -r/--receiver is required")
	}
	if req.Subject == "" {
		return req, errors.New("-s/--subject is required")
	}
	if strings.TrimSpace(req.TxtContent) == "" && strings.TrimSpace(req.HtmlContent) == "" {
		return req, errors.New("either -t/--txt or --html/-H must be provided")
	}

	for _, item := range opts.files {
		name, path, err := parseFileSpec(item)
		if err != nil {
			return req, err
		}
		if err := req.AppendFile(name, path); err != nil {
			return req, fmt.Errorf("append file failed (name=%s path=%s): %w", name, path, err)
		}
	}

	return req, nil
}

func usage() {
	fmt.Printf(`unimail-client v%s

Commands:
  version           print current version
  update            check latest release of %s without installing it
  upgrade           replace current executable with the latest release if outdated
										disabled for package-manager installations such as apt/winget/brew


Options:
  -k, --key         API key (default from env UNIMAIL_KEY)
  -f, --from        set the optional sender email address (UnimailReq.From)
  -n, --nickname    set the optional sender display name (UnimailReq.Nickname)
  -r, --receiver    set UnimailReq.Receivers, repeatable
  -c, --cc          set UnimailReq.Cc
  -b, --bb          set UnimailReq.Bcc (also supports --bcc)
  -s, --subject     set UnimailReq.Subject
  -t, --txt         set UnimailReq.TxtContent
  --html, -H        set UnimailReq.HtmlContent
  --route           set UnimailReq.Route
	--file            attachment pair in the form name;path
										repeat --file for multiple attachments
										e.g. --file "report.pdf;./report.pdf"
										e.g. --file "a.txt;./a.txt" --file "b.txt;./b.txt"
  -v, -V, --version show current version
  -h, --help        show help

Examples:
  unimail-client -k xxx -f sender@example.com -n "Sender" -r a@x.com -r b@x.com -s "Hello" -t "Plain"
  unimail-client --nickname "Sender" --receiver a@x.com --subject "Hi" --html "<b>Hi</b>"
  unimail-client --file "log.txt;./log.txt" -r a@x.com -s "with file" -t "ok"
`, VERSION, defaultRepo)
}

func printVersion() {
	fmt.Printf("unimail-client version %s (install: %s)\n", VERSION, currentInstallMethod())
}

func checkForUpdate(repo string) error {
	release, err := fetchLatestRelease(repo)
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(release.TagName), "v")

	if compareSemver(VERSION, latest) >= 0 {
		fmt.Printf("already up to date: current=%s latest=%s\n", VERSION, latest)
		return nil
	}

	fmt.Printf("new version available: current=%s latest=%s; run unimail-client upgrade to install it\n", VERSION, latest)
	return nil
}

func upgradeToLatest(repo string) error {
	method := currentInstallMethod()
	if isPackageManagedInstall(method) {
		return fmt.Errorf("auto update is disabled for %s installations; please update with your system package manager", method)
	}

	release, err := fetchLatestRelease(repo)
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(release.TagName), "v")

	if compareSemver(VERSION, latest) >= 0 {
		fmt.Printf("already up to date: current=%s latest=%s\n", VERSION, latest)
		return nil
	}

	archiveName := releaseArchiveName(runtime.GOOS, runtime.GOARCH, currentGOARM())
	assets := make(map[string]string, len(release.Assets))
	for _, asset := range release.Assets {
		assets[asset.Name] = asset.BrowserDownloadURL
	}
	archiveURL := assets[archiveName]
	if archiveURL == "" {
		return fmt.Errorf("release asset not found for %s/%s: %s", runtime.GOOS, runtime.GOARCH, archiveName)
	}

	fmt.Printf("updating current executable from %s to %s ...\n", VERSION, latest)
	archiveData, err := downloadReleaseAsset(archiveURL)
	if err != nil {
		return fmt.Errorf("download %s failed: %w", archiveName, err)
	}

	binaryData, err := extractReleaseBinary(archiveName, archiveData)
	if err != nil {
		return fmt.Errorf("extract %s failed: %w", archiveName, err)
	}
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve current executable failed: %w", err)
	}
	if resolvedPath, resolveErr := filepath.EvalSymlinks(executablePath); resolveErr == nil {
		executablePath = resolvedPath
	}
	executablePath = filepath.Clean(executablePath)
	if err := replaceExecutable(executablePath, binaryData); err != nil {
		return fmt.Errorf("replace current executable %s failed: %w", executablePath, err)
	}

	fmt.Printf("upgrade completed: %s\n", executablePath)
	return nil
}

func releaseArchiveName(goos string, goarch string, goarm string) string {
	suffix := goos + "_" + goarch
	if goarch == "arm" {
		suffix += "v" + goarm
	}
	extension := ".tar.gz"
	if goos == "windows" {
		extension = ".zip"
	}
	return "unimail-client_" + suffix + extension
}

func currentGOARM() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "GOARM" && setting.Value != "" {
				return strings.SplitN(setting.Value, ",", 2)[0]
			}
		}
	}
	if goarm := strings.TrimSpace(os.Getenv("GOARM")); goarm != "" {
		return strings.SplitN(goarm, ",", 2)[0]
	}
	return "7"
}

func downloadReleaseAsset(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "unimail-client")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned status %d", resp.StatusCode)
	}

	const maxReleaseAssetSize = 128 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseAssetSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxReleaseAssetSize {
		return nil, fmt.Errorf("asset exceeds %d bytes", maxReleaseAssetSize)
	}
	return data, nil
}

func extractReleaseBinary(archiveName string, archiveData []byte) ([]byte, error) {
	binaryName := "unimail-client"
	if strings.HasSuffix(archiveName, ".zip") {
		binaryName += ".exe"
		zipReader, err := zip.NewReader(bytes.NewReader(archiveData), int64(len(archiveData)))
		if err != nil {
			return nil, err
		}
		for _, file := range zipReader.File {
			if file.FileInfo().IsDir() || filepath.Base(file.Name) != binaryName {
				continue
			}
			reader, err := file.Open()
			if err != nil {
				return nil, err
			}
			defer reader.Close()
			return readBinary(reader)
		}
		return nil, fmt.Errorf("%s not found in archive", binaryName)
	}

	gzipReader, err := gzip.NewReader(bytes.NewReader(archiveData))
	if err != nil {
		return nil, err
	}
	defer gzipReader.Close()

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s not found in archive", binaryName)
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag == tar.TypeReg && filepath.Base(header.Name) == binaryName {
			return readBinary(tarReader)
		}
	}
}

func readBinary(reader io.Reader) ([]byte, error) {
	const maxBinarySize = 128 << 20
	data, err := io.ReadAll(io.LimitReader(reader, maxBinarySize+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("binary is empty")
	}
	if len(data) > maxBinarySize {
		return nil, fmt.Errorf("binary exceeds %d bytes", maxBinarySize)
	}
	return data, nil
}

func replaceExecutable(executablePath string, binaryData []byte) error {
	info, err := os.Stat(executablePath)
	if err != nil {
		return err
	}
	tempFile, err := os.CreateTemp(filepath.Dir(executablePath), ".unimail-client-upgrade-*")
	if err != nil {
		return err
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	if _, err := tempFile.Write(binaryData); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Chmod(info.Mode().Perm()); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Sync(); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}

	if runtime.GOOS != "windows" {
		return os.Rename(tempPath, executablePath)
	}

	backupPath := executablePath + ".old"
	if err := os.Remove(backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove previous backup failed: %w", err)
	}
	if err := os.Rename(executablePath, backupPath); err != nil {
		return fmt.Errorf("backup current executable failed: %w", err)
	}
	if err := os.Rename(tempPath, executablePath); err != nil {
		_ = os.Rename(backupPath, executablePath)
		return err
	}
	return nil
}

func currentInstallMethod() string {
	method := strings.ToLower(strings.TrimSpace(INSTALL_METHOD))
	if method == "" {
		method = "direct"
	}
	if method != "direct" {
		return method
	}
	if detected := detectedPackageManagerInstall(); detected != "" {
		return detected
	}
	return method
}

func isPackageManagedInstall(method string) bool {
	switch method {
	case "apt", "deb", "debian", "winget", "brew", "homebrew", "package", "package-manager", "package_manager":
		return true
	default:
		return false
	}
}

func detectedPackageManagerInstall() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}

	paths := []string{exe}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != exe {
		paths = append(paths, resolved)
	}

	for _, path := range paths {
		exePath := strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
		if runtime.GOOS == "windows" && strings.Contains(exePath, "/microsoft/winget/") {
			return "winget"
		}
		if strings.Contains(exePath, "/usr/local/cellar/") ||
			strings.Contains(exePath, "/homebrew/cellar/") ||
			strings.Contains(exePath, "/.linuxbrew/cellar/") ||
			strings.Contains(exePath, "/homebrew/bin/") ||
			strings.Contains(exePath, "/.linuxbrew/bin/") {
			return "brew"
		}
	}
	return ""
}

func fetchLatestRelease(repo string) (releaseInfo, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return releaseInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "unimail-client")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return releaseInfo{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return releaseInfo{}, fmt.Errorf("github releases api returned status %d", resp.StatusCode)
	}

	var info releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return releaseInfo{}, err
	}
	if strings.TrimSpace(info.TagName) == "" {
		return releaseInfo{}, errors.New("latest release tag is empty")
	}
	return info, nil
}

func parseFileSpec(item string) (string, string, error) {
	parts := strings.SplitN(item, ";", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("--file expects exactly one name;path pair, got: %q", item)
	}

	name := strings.TrimSpace(parts[0])
	path := strings.TrimSpace(parts[1])
	if name == "" || path == "" {
		return "", "", fmt.Errorf("--file expects non-empty name and path, got: %q", item)
	}

	return name, path, nil
}

func compareSemver(a string, b string) int {
	aParts := parseVersion(a)
	bParts := parseVersion(b)
	maxLen := len(aParts)
	if len(bParts) > maxLen {
		maxLen = len(bParts)
	}
	for i := 0; i < maxLen; i++ {
		av := 0
		bv := 0
		if i < len(aParts) {
			av = aParts[i]
		}
		if i < len(bParts) {
			bv = bParts[i]
		}
		if av > bv {
			return 1
		}
		if av < bv {
			return -1
		}
	}
	return 0
}

func parseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" {
		return []int{0}
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, n)
	}
	return out
}
