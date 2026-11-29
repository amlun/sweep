//go:build !darwin

package scan

import "context"

func defaultProcess(context.Context, []string) (bool, bool, error) {
	return false, false, nil
}

func defaultRunningBundles(context.Context) (map[string]struct{}, bool, error) {
	return nil, false, nil
}

func defaultOpenFiles(context.Context) ([]string, bool, error) {
	return nil, false, nil
}
