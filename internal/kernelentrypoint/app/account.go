package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

const userName = "work"

// prepareAccount writes the user, the groups, the home and the sudoers file under root.
func prepareAccount(root string, cfg kernelentrypoint.Config) error {
	shell := "/bin/sh"
	if _, err := os.Stat(filepath.Join(root, "bin/bash")); err == nil {
		shell = "/bin/bash"
	}
	if err := editFile(filepath.Join(root, "etc/passwd"), func(lines []string) []string {
		return passwdLines(lines, cfg, shell)
	}); err != nil {
		return err
	}
	if err := editFile(filepath.Join(root, "etc/group"), func(lines []string) []string {
		return groupLines(lines, cfg)
	}); err != nil {
		return err
	}
	if err := prepareHome(filepath.Join(root, homeDir), cfg); err != nil {
		return err
	}
	return prepareSudoers(filepath.Join(root, "etc/sudoers.d"), cfg.UseSudo)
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
// member of the latter. A group `work` of another gid is replaced.
func groupLines(lines []string, cfg kernelentrypoint.Config) []string {
	gids := slices.Concat([]uint32{cfg.MainGID}, cfg.SupplementaryGID)
	found := map[string]bool{}
	for i, line := range lines {
		f := strings.Split(line, ":")
		if len(f) < 4 {
			continue
		}
		found[f[2]] = true
		members := strings.FieldsFunc(f[3], func(r rune) bool { return r == ',' })
		for _, gid := range cfg.SupplementaryGID {
			if f[2] == strconv.FormatUint(uint64(gid), 10) && !slices.Contains(members, userName) {
				f[3] = strings.Join(append(members, userName), ",")
				lines[i] = strings.Join(f, ":")
			}
		}
	}
	mainGID := strconv.FormatUint(uint64(cfg.MainGID), 10)
	lines = slices.DeleteFunc(lines, func(line string) bool {
		f := strings.Split(line, ":")
		return f[0] == userName && len(f) > 2 && f[2] != mainGID
	})
	for i, gid := range gids {
		text := strconv.FormatUint(uint64(gid), 10)
		switch {
		case found[text]:
		case i == 0:
			lines = append(lines, userName+":x:"+text+":")
		default:
			lines = append(lines, "group"+text+":x:"+text+":"+userName)
		}
	}
	return lines
}

// editFile rewrites the lines of a file of the image. It reads no link, which could show the
// content of another file.
func editFile(path string, edit func([]string) []string) error {
	var data []byte
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return fmt.Errorf("stat %s: %w", path, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file", path)
	default:
		if data, err = os.ReadFile(path); err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
	}
	lines := strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' })
	return replaceFile(path, strings.Join(edit(lines), "\n")+"\n", 0o644)
}

// replaceFile renames a new file over path, so that nothing is written through a link.
func replaceFile(path, content string, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".entrypoint-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	// After the rename there is nothing to remove.
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.WriteString(content); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Chmod(mode); err != nil {
		return fmt.Errorf("set the mode of %s: %w", path, err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// prepareHome makes the home and gives it, not its content, to the user. A link is refused.
func prepareHome(path string, cfg kernelentrypoint.Config) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("make the home: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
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

// prepareSudoers writes the rule of the user, or removes the one a committed image holds.
func prepareSudoers(dir string, useSudo bool) error {
	path := filepath.Join(dir, "01-bai-work")
	if !useSudo {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("make %s: %w", dir, err)
	}
	return replaceFile(path, userName+" ALL=(ALL:ALL) NOPASSWD:ALL\n", 0o440)
}
