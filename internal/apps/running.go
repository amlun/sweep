package apps

import "context"

// RunningApplications shares one fresh process snapshot for a display refresh.
// Execution continues to use RunningContext independently for each application.
func RunningApplications(ctx context.Context, paths []string) map[string]bool {
	return runningApplications(ctx, paths, runningProcessSnapshot)
}

func runningApplications(ctx context.Context, paths []string, snapshot func(context.Context) (string, error)) map[string]bool {
	running := make(map[string]bool)
	if len(paths) == 0 || ctx.Err() != nil {
		return running
	}
	output, err := snapshot(ctx)
	if err != nil || ctx.Err() != nil {
		return running
	}
	for _, path := range paths {
		if ctx.Err() != nil {
			return map[string]bool{}
		}
		if hasRunningBundle(output, path) {
			running[path] = true
		}
	}
	return running
}
