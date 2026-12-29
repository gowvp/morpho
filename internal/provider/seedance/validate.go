package seedance

// ValidateRequest checks the actual materialized request locally. It neither
// creates a task nor performs HTTP/network operations. Call after the local
// images have been read, before transitioning to Submitting.
func ValidateRequest(req Request) error {
	_, err := makeBody(req)
	return err
}
