package app

// ReplayGroups are the distinct differences among the failures, most failures first
// (rust-anything's mismatch::replay_groups), for `app shadow`.
func ReplayGroups(failures []Failure) []Group { return groupsOf(failures) }
