package main

// Where the game looks for the original game files. A player points the
// port at their installation (port.json "installs", set from the game
// folder window); copies in an original/<lang> folder next to the program,
// in the user data folder or in the working directory are found as well.

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
)

// installSources are the places one run searches, in order: installs by
// path first, then folders holding one install per language subfolder.
type installSources struct {
	paths []string
	dirs  []string
	// explicit: given by -install / -installs, so port.json and the
	// default folders are not searched.
	explicit bool
}

// defaultInstallDirs are the folders searched for original/<lang> copies:
// next to the program (a portable folder), in the user data folder, and in
// the working directory (go run).
func defaultInstallDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "original"))
	}
	if d, err := userDataDir(); err == nil {
		dirs = append(dirs, filepath.Join(d, "open-nations", "original"))
	}
	dirs = append(dirs, "original")
	seen := map[string]bool{}
	out := dirs[:0]
	for _, d := range dirs {
		if a := absPath(d); !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

// installSourcesFor builds the run's sources from the flags and port.json.
func installSourcesFor(flagPaths []string, flagDir string, port portSettings) installSources {
	if len(flagPaths) > 0 || flagDir != "" {
		src := installSources{paths: flagPaths, explicit: true}
		if flagDir != "" {
			src.dirs = []string{flagDir}
		}
		return src
	}
	return installSources{paths: port.Installs, dirs: defaultInstallDirs()}
}

// installEntry is one install candidate as the game folder window lists it.
type installEntry struct {
	Root    string
	Install assets.Install
	Err     error // nil: the install passed the checks
	// Configured: a path the player gave (removable), not a folder find.
	Configured bool
	// Shadowed: valid, but an earlier entry has the same language.
	Shadowed bool
}

func (e installEntry) used() bool { return e.Err == nil && !e.Shadowed }

// scanInstalls checks every source. The first valid install of a language
// is used; later ones are shadowed.
func scanInstalls(src installSources) []installEntry {
	var out []installEntry
	seenRoot := map[string]bool{}
	seenLang := map[string]bool{}
	add := func(e installEntry) {
		if e.Err == nil {
			l := strings.ToLower(e.Install.Lang)
			e.Shadowed = seenLang[l]
			seenLang[l] = true
		}
		out = append(out, e)
	}
	for _, p := range src.paths {
		root := absPath(expandHome(p))
		if seenRoot[root] {
			continue
		}
		seenRoot[root] = true
		var in assets.Install
		var err error
		for _, c := range installCandidates(p) {
			if in, err = assets.InstallAt(c); err == nil {
				break
			}
		}
		add(installEntry{Root: root, Install: in, Err: err, Configured: true})
	}
	for _, d := range src.dirs {
		ok, bad := assets.DiscoverInstalls(d)
		for _, in := range ok {
			if root := absPath(in.Root); !seenRoot[root] {
				seenRoot[root] = true
				add(installEntry{Root: root, Install: in})
			}
		}
		for _, r := range bad {
			if r.Lang == "" && errors.Is(r.Err, fs.ErrNotExist) {
				continue // the folder does not exist: nothing to report
			}
			if root := absPath(r.Root); !seenRoot[root] {
				seenRoot[root] = true
				add(installEntry{Root: root, Install: assets.Install{Lang: r.Lang, Root: r.Root}, Err: r.Err})
			}
		}
	}
	return out
}

// usableInstalls splits the entries into the installs the run may use
// (sorted by language code) and the rejected ones.
func usableInstalls(entries []installEntry) ([]assets.Install, []assets.RejectedInstall) {
	var valid []assets.Install
	var rejected []assets.RejectedInstall
	for _, e := range entries {
		switch {
		case e.Err != nil:
			rejected = append(rejected, assets.RejectedInstall{Lang: e.Install.Lang, Root: e.Root, Err: e.Err})
		case e.Shadowed:
			log.Printf("game: install %s not used: another %s install comes first", e.Root, e.Install.Lang)
		default:
			valid = append(valid, e.Install)
		}
	}
	sort.SliceStable(valid, func(i, j int) bool { return valid[i].Lang < valid[j].Lang })
	return valid, rejected
}

// installCandidates are the folders tried for a path the player gave: the
// path itself, and its parent when the player picked Bin or Data inside the
// install.
func installCandidates(p string) []string {
	root := absPath(expandHome(strings.TrimSpace(p)))
	c := []string{root}
	switch strings.ToLower(filepath.Base(root)) {
	case "bin", "data":
		c = append(c, filepath.Dir(root))
	}
	return c
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// relaunch runs this program again with the same arguments, without
// -setup unless setup is set, waits for it and returns its exit code.
// Ebiten runs one game per process, so the game folder window and the game
// are separate runs.
func relaunch(setup bool) int {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("game: restart: %v", err)
		return 1
	}
	cmd := exec.Command(exe, relaunchArgs(os.Args[1:], setup)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		log.Printf("game: restart: %v", err)
		return 1
	}
	return 0
}

// relaunchArgs are the arguments of the next run: these, without -setup,
// with -setup first when setup is set.
func relaunchArgs(args []string, setup bool) []string {
	var out []string
	if setup {
		out = append(out, "-setup")
	}
	for _, a := range args {
		name := strings.TrimLeft(a, "-")
		if strings.HasPrefix(a, "-") && (name == "setup" || strings.HasPrefix(name, "setup=")) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// desktopCommand is a helper program of the desktop: the clipboard reader
// or the folder picker. Ebiten has neither, and the port takes no cgo
// dependency for them.
type desktopCommand struct {
	name string
	args []string
}

func (c *desktopCommand) run(timeout time.Duration) (string, error) {
	cmd := exec.Command(c.name, c.args...)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.Output()
		close(done)
	}()
	if timeout > 0 {
		select {
		case <-done:
		case <-time.After(timeout):
			if cmd.Process != nil {
				cmd.Process.Kill()
			}
			<-done
			return "", fmt.Errorf("%s did not answer", c.name)
		}
	} else {
		<-done
	}
	return strings.TrimSpace(string(out)), err
}

// powershell runs a script with UTF-8 output (the console default is the
// OEM code page, which would garble non-ASCII paths).
func powershell(script string) *desktopCommand {
	return &desktopCommand{"powershell", []string{"-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding = [Text.Encoding]::UTF8; " + script}}
}

// firstAvailable is the first command whose program is installed, or nil.
func firstAvailable(cmds ...*desktopCommand) *desktopCommand {
	for _, c := range cmds {
		if _, err := exec.LookPath(c.name); err == nil {
			return c
		}
	}
	return nil
}

// clipboardCommand reads the clipboard as text, or is nil.
func clipboardCommand() *desktopCommand {
	switch runtime.GOOS {
	case "windows":
		return firstAvailable(powershell("Get-Clipboard -Raw"))
	case "darwin":
		return firstAvailable(&desktopCommand{"pbpaste", nil})
	}
	var cmds []*desktopCommand
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		cmds = append(cmds, &desktopCommand{"wl-paste", []string{"--no-newline"}})
	}
	cmds = append(cmds, &desktopCommand{"xclip", []string{"-o", "-selection", "clipboard"}},
		&desktopCommand{"xsel", []string{"--clipboard", "--output"}})
	return firstAvailable(cmds...)
}

// folderPickerCommand shows the desktop's folder dialog and prints the
// chosen folder, or is nil.
func folderPickerCommand(title string) *desktopCommand {
	switch runtime.GOOS {
	case "windows":
		return firstAvailable(powershell("Add-Type -AssemblyName System.Windows.Forms; " +
			"$d = New-Object System.Windows.Forms.FolderBrowserDialog; " +
			"$d.Description = '" + strings.ReplaceAll(title, "'", "''") + "'; " +
			"if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { $d.SelectedPath }"))
	case "darwin":
		return firstAvailable(&desktopCommand{"osascript", []string{"-e",
			`POSIX path of (choose folder with prompt "` + strings.ReplaceAll(title, `"`, `'`) + `")`}})
	}
	return firstAvailable(
		&desktopCommand{"zenity", []string{"--file-selection", "--directory", "--title=" + title}},
		&desktopCommand{"kdialog", []string{"--getexistingdirectory", ".", "--title", title}})
}

// cleanPastedPath strips what a copied path often carries: surrounding
// quotes (Windows "Copy as path"), a file:// prefix and line breaks.
func cleanPastedPath(s string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	s = strings.Trim(s, `"'`)
	if strings.HasPrefix(s, "file://") {
		if u, err := url.PathUnescape(strings.TrimPrefix(s, "file://")); err == nil {
			s = u
		}
	}
	return s
}
