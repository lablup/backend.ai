package app

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

const userName = "work"

// prepareAccount writes the user, the groups, the home and the sudoers file under root. It
// follows no link below root: an image with a link at /etc or /home is refused.
func prepareAccount(root string, cfg kernelentrypoint.Config) error {
	shell := "/bin/sh"
	if _, err := os.Stat(root + "/bin/bash"); err == nil {
		shell = "/bin/bash"
	}
	etc, err := openDir(root, "etc")
	if err != nil {
		return err
	}
	defer func() { _ = etc.Close() }()
	if err := editFile(etc, "passwd", func(lines []string) []string {
		return passwdLines(lines, cfg, shell)
	}); err != nil {
		return err
	}
	if err := editFile(etc, "group", func(lines []string) []string {
		return groupLines(lines, cfg)
	}); err != nil {
		return err
	}
	if err := prepareHome(root, cfg); err != nil {
		return err
	}
	if err := prepareSocketDir(root, cfg); err != nil {
		return err
	}
	return prepareSudoers(etc, cfg.UseSudo)
}

// openDir opens the directory path under root, making the missing parts. The caller closes it.
func openDir(root, path string) (*os.Root, error) {
	top, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", root, err)
	}
	defer func() { _ = top.Close() }()
	return descend(top, strings.Split(path, "/"))
}

func descend(parent *os.Root, parts []string) (*os.Root, error) {
	child, err := enterDir(parent, parts[0])
	if err != nil || len(parts) == 1 {
		return child, err
	}
	defer func() { _ = child.Close() }()
	return descend(child, parts[1:])
}

// enterDir opens the directory name of parent, which is not a link.
func enterDir(parent *os.Root, name string) (*os.Root, error) {
	if err := parent.Mkdir(name, 0o755); err != nil && !os.IsExist(err) {
		return nil, fmt.Errorf("make %s: %w", name, err)
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", name, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", name)
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	return dir, nil
}

// passwdLines puts the user in place of the entries of its name and of its uid. The password
// field `*` needs no shadow entry.
func passwdLines(lines []string, cfg kernelentrypoint.Config, shell string) []string {
	uid := strconv.FormatUint(uint64(cfg.UID), 10)
	lines = slices.DeleteFunc(lines, func(line string) bool {
		f := strings.Split(line, ":")
		return f[0] == userName || (len(f) > 2 && f[2] == uid)
	})
	return append(lines, fmt.Sprintf("%s:*:%s:%d:User:%s:%s", userName, uid, cfg.MainGID, homeDir, shell))
}

// groupLines makes a group of the main gid and of each supplementary gid exist, and the user a
// member of the latter. A group `work` of another gid is renamed when the user is in it, else
// removed.
func groupLines(lines []string, cfg kernelentrypoint.Config) []string {
	mainGID := strconv.FormatUint(uint64(cfg.MainGID), 10)
	others := map[string]bool{}
	for _, gid := range cfg.SupplementaryGID {
		others[strconv.FormatUint(uint64(gid), 10)] = true
	}
	lines = slices.DeleteFunc(lines, func(line string) bool {
		f := strings.Split(line, ":")
		return f[0] == userName && len(f) > 2 && f[2] != mainGID && !others[f[2]]
	})
	found := map[string]bool{}
	for i, line := range lines {
		f := strings.Split(line, ":")
		if len(f) < 4 {
			continue
		}
		found[f[2]] = true
		if !others[f[2]] {
			continue
		}
		if f[0] == userName {
			f[0] = "group" + f[2]
		}
		members := strings.FieldsFunc(f[3], func(r rune) bool { return r == ',' })
		if !slices.Contains(members, userName) {
			f[3] = strings.Join(append(members, userName), ",")
		}
		lines[i] = strings.Join(f, ":")
	}
	if !found[mainGID] {
		lines = append(lines, userName+":x:"+mainGID+":")
	}
	for _, gid := range cfg.SupplementaryGID {
		text := strconv.FormatUint(uint64(gid), 10)
		if !found[text] {
			found[text] = true
			lines = append(lines, "group"+text+":x:"+text+":"+userName)
		}
	}
	return lines
}

// editFile rewrites the lines of a file of the image. It reads no link, which could show the
// content of another file.
func editFile(dir *os.Root, name string, edit func([]string) []string) error {
	data, err := readFile(dir, name)
	if err != nil {
		return err
	}
	lines := strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' })
	return replaceFile(dir, name, strings.Join(edit(lines), "\n")+"\n", 0o644)
}

// readFile returns the content of a regular file, nothing without one.
func readFile(dir *os.Root, name string) ([]byte, error) {
	info, err := dir.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

// replaceFile renames a new file over name, so that nothing is written through a link.
func replaceFile(dir *os.Root, name, content string, mode os.FileMode) error {
	tmp := name + ".entrypoint"
	if err := dir.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", tmp, err)
	}
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(content); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := f.Chmod(mode); err != nil {
		return fmt.Errorf("set the mode of %s: %w", name, err)
	}
	if err := dir.Rename(tmp, name); err != nil {
		return fmt.Errorf("replace %s: %w", name, err)
	}
	return nil
}

// prepareHome makes the home and gives it, not its content, to the user.
func prepareHome(root string, cfg kernelentrypoint.Config) error {
	home, err := openDir(root, strings.TrimPrefix(homeDir, "/"))
	if err != nil {
		return fmt.Errorf("prepare the home: %w", err)
	}
	defer func() { _ = home.Close() }()
	f, err := home.Open(".")
	if err != nil {
		return fmt.Errorf("open the home: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat the home: %w", err)
	}
	// A mounted home of the user may refuse a change of owner, so only a different one is changed.
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == cfg.UID && st.Gid == cfg.MainGID {
		return nil
	}
	if err := f.Chown(int(cfg.UID), int(cfg.MainGID)); err != nil {
		return fmt.Errorf("give the home to the user: %w", err)
	}
	return nil
}

// prepareSocketDir makes the directory of the app socket, which the user alone enters. The user
// cannot replace it, for only root writes its parent.
func prepareSocketDir(root string, cfg kernelentrypoint.Config) error {
	// Before anything is made there: a mounted folder is shared, and keeps its owner and mode.
	if err := refuseMountedSocketDir(root, cfg.Mounts); err != nil {
		return err
	}
	dir, err := openDir(root, strings.TrimPrefix(kernelentrypoint.SocketDir, "/"))
	if err != nil {
		return fmt.Errorf("prepare the socket directory: %w", err)
	}
	defer func() { _ = dir.Close() }()
	f, err := dir.Open(".")
	if err != nil {
		return fmt.Errorf("open the socket directory: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := f.Chown(int(cfg.UID), int(cfg.MainGID)); err != nil {
		return fmt.Errorf("give the socket directory to the user: %w", err)
	}
	if err := f.Chmod(0o700); err != nil {
		return fmt.Errorf("set the mode of the socket directory: %w", err)
	}
	return nil
}

// prepareSudoers writes the rule of the user, or removes the one a committed image holds.
func prepareSudoers(etc *os.Root, useSudo bool) error {
	dir, err := enterDir(etc, "sudoers.d")
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	const rule = "01-bai-work"
	if !useSudo {
		if err := dir.Remove(rule); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", rule, err)
		}
		return nil
	}
	return replaceFile(dir, rule, userName+" ALL=(ALL:ALL) NOPASSWD:ALL\n", 0o440)
}
