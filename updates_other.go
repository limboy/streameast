//go:build !darwin

package main

import "github.com/egoist/mygo"

func configureUpdates() {}

func applicationMenu() *mygo.MenuItem {
	return &mygo.MenuItem{Role: mygo.RoleAppMenu}
}
