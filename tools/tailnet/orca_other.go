//go:build !linux

package main

func managedOrca(string) (orcaTarget, bool) {
	return orcaTarget{}, false
}
