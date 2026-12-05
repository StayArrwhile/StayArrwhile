//go:build !windows

package importer

import (
	"os"
	"os/user"
	"strconv"
)

func chownGroup(path, group string) error {
	g, err := user.LookupGroup(group)
	if err != nil {
		if _, nerr := strconv.Atoi(group); nerr != nil {
			return err
		}
		g = &user.Group{Gid: group}
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return err
	}
	return os.Lchown(path, -1, gid)
}
