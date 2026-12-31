//go:build !cgo

package controller

// astraRepoMapASTExtract is unavailable without cgo; callers fall back to the
// regex extractor so repo_map/find_symbol keep working on CGO_ENABLED=0 builds.
func astraRepoMapASTExtract(filename, content string) ([]astraRepoMapSymbol, []string, bool) {
	return nil, nil, false
}
