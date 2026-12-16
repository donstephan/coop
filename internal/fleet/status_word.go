package fleet

import "coop/internal/hub"

// StatusWord folds a status into busy, waiting or idle, which is all the
// finished-carrier check needs. Done and the unknown statuses read idle:
// nothing is running either way.
func StatusWord(s hub.Status) string {
	switch s {
	case hub.StatusWorking:
		return "busy"
	case hub.StatusNeedsInput:
		return "waiting"
	}
	return "idle"
}
