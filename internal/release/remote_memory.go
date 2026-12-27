package release

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	memoryBranch   = "ci-kit-releases"
	memoryFile     = "releases.json"
	maxMemoryBytes = 900 << 10
)

var errMemoryConflict = errors.New("release memory changed concurrently. Reload and retry")

func (r *remote) readMemory() (data []byte, revision string, err error) {
	var ref struct{ Object struct{ Type, SHA string } }
	err = r.api("GET", "/git/ref/heads/"+memoryBranch, nil, &ref)
	if remoteStatus(err, 404) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if ref.Object.Type != "commit" || !remoteSHA.MatchString(ref.Object.SHA) {
		return nil, "", errors.New("invalid release memory branch head")
	}
	revision = ref.Object.SHA
	// Read the exact commit, never the possibly moved branch tip.
	var file struct{ Encoding, Type, Content string }
	if err = r.api("GET", "/contents/"+memoryFile+"?ref="+revision, nil, &file); err != nil {
		if remoteStatus(err, 404) {
			return nil, "", fmt.Errorf("refusing to reuse branch %s without %s", memoryBranch, memoryFile)
		}
		return nil, "", err
	}
	data, err = base64.StdEncoding.DecodeString(file.Content)
	if err != nil || file.Encoding != "base64" || file.Type != "file" || !json.Valid(data) || len(data) > maxMemoryBytes {
		return nil, "", errors.New("release memory must be a JSON file up to 900 KiB")
	}
	return data, revision, nil
}

func (r *remote) createObject(path string, payload any) (string, error) {
	var result struct{ SHA string }
	if err := r.api("POST", path, payload, &result); err != nil {
		return "", err
	}
	if !remoteSHA.MatchString(result.SHA) {
		return "", errors.New("missing object ID for release memory")
	}
	return result.SHA, nil
}

func (r *remote) writeMemory(data []byte, revision string) error {
	if !json.Valid(data) || len(data) > maxMemoryBytes {
		return errors.New("release memory must be valid JSON up to 900 KiB")
	}
	tree := map[string]any{"tree": []map[string]string{{"path": memoryFile, "mode": "100644", "type": "blob", "content": string(data)}}}
	parents := []string{}
	if revision != "" {
		if !remoteSHA.MatchString(revision) {
			return errors.New("invalid release memory revision")
		}
		var base struct{ Tree struct{ SHA string } }
		if err := r.api("GET", "/git/commits/"+revision, nil, &base); err != nil {
			return err
		}
		if !remoteSHA.MatchString(base.Tree.SHA) {
			return errors.New("invalid release memory tree")
		}
		tree["base_tree"] = base.Tree.SHA
		parents = append(parents, revision)
	}
	treeSHA, err := r.createObject("/git/trees", tree)
	if err != nil {
		return err
	}
	commitSHA, err := r.createObject("/git/commits", map[string]any{
		"message": "Record release notes [skip ci]", "tree": treeSHA, "parents": parents,
	})
	if err != nil {
		return err
	}
	if revision == "" {
		err = r.api("POST", "/git/refs", map[string]string{"ref": "refs/heads/" + memoryBranch, "sha": commitSHA}, nil)
	} else {
		err = r.api("PATCH", "/git/refs/heads/"+memoryBranch, map[string]any{"force": false, "sha": commitSHA}, nil)
	}
	if remoteStatus(err, 409) || remoteStatus(err, 422) {
		return fmt.Errorf("%w: %v", errMemoryConflict, err)
	}
	return err
}
