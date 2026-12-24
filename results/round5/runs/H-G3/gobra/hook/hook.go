package hook

// @ ensures failed ==> res == onFailure
// @ ensures !failed ==> res == onSuccess
// @ decreases
func ForTask(failed bool, onSuccess, onFailure string) (res string) {
	if failed {
		return onFailure
	}
	return onSuccess
}

// @ ensures failed ==> res == onFailure
// @ ensures !failed && completed ==> res == onSuccess
// @ ensures !failed && !completed ==> res == ""
// @ decreases
func ForGraph(failed, completed bool, onSuccess, onFailure string) (res string) {
	if failed {
		return onFailure
	}
	if completed {
		return onSuccess
	}
	return ""
}
