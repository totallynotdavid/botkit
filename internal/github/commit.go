package github

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/risinghq/botkit/messaging"
)

const (
	maxFiles  = 300
	maxCommit = 40 << 20
	// maxInline is the largest text that goes with the list of the files. A larger one
	// is sent on its own.
	maxInline = 1 << 20

	megabyte = 1 << 20
)

// File is a whole file to put in a repository.
type File struct {
	Path string
	Data []byte
}

// Commit is a change that is in a repository.
type Commit struct {
	Branch, Hash, Link string
}

type hashed struct {
	Hash string `json:"sha"`
}

// entry is a file in a tree. It has either its text or the hash of its data.
type entry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	Text string `json:"content,omitempty"`
	Hash string `json:"sha,omitempty"`
}

var branchName = regexp.MustCompile(`^\w[\w-]*(?:[./][\w-]+)*$`)

// Commit puts files into branch in one commit, over what was at their paths. An
// empty branch is the main one. It refuses when someone else changed the branch
// meanwhile.
func (c Client) Commit(ctx context.Context, name, branch, message string, files []File) (Commit, error) {
	err := checkFiles(files)
	if err != nil {
		return Commit{}, err
	}

	branch, err = c.branchOf(ctx, name, branch)
	if err != nil {
		return Commit{}, err
	}

	if !branchName.MatchString(branch) {
		return Commit{}, messaging.Refuse("%q is not a branch.", branch)
	}

	store := "/repos/" + name + "/git"

	var head struct {
		Object hashed `json:"object"`
	}

	err = c.get(ctx, store+"/ref/heads/"+branch, &head)
	if err != nil {
		return Commit{}, err
	}

	tree, err := c.tree(ctx, store, head.Object.Hash, files)
	if err != nil {
		return Commit{}, err
	}

	var made struct {
		hashed

		Link string `json:"html_url"`
	}

	err = c.ask(ctx, http.MethodPost, store+"/commits", map[string]any{
		"message": message, "tree": tree, "parents": []string{head.Object.Hash},
	}, &made)
	if err != nil {
		return Commit{}, err
	}

	// Without force, GitHub refuses to drop a commit that came in between.
	err = c.ask(ctx, http.MethodPatch, store+"/refs/heads/"+branch, made.hashed, nil)
	if err != nil {
		return Commit{}, err
	}

	return Commit{Branch: branch, Hash: made.Hash, Link: made.Link}, nil
}

// tree makes what the repository looks like with files on top of the commit called
// parent, and returns the hash of it.
func (c Client) tree(ctx context.Context, store, parent string, files []File) (string, error) {
	var base struct {
		Tree hashed `json:"tree"`
	}

	err := c.get(ctx, store+"/commits/"+parent, &base)
	if err != nil {
		return "", err
	}

	entries := make([]entry, 0, len(files))

	for _, file := range files {
		one := entry{Path: file.Path, Mode: "100644", Type: "blob"}

		if isText(file.Data) {
			one.Text = string(file.Data)
		} else {
			one.Hash, err = c.blob(ctx, store, file.Data)
			if err != nil {
				return "", err
			}
		}

		entries = append(entries, one)
	}

	var made hashed

	err = c.ask(ctx, http.MethodPost, store+"/trees", map[string]any{"base_tree": base.Tree.Hash, "tree": entries}, &made)

	return made.Hash, err
}

func (c Client) blob(ctx context.Context, store string, data []byte) (string, error) {
	var made hashed

	err := c.ask(ctx, http.MethodPost, store+"/blobs", map[string]any{"content": data, "encoding": "base64"}, &made)

	return made.Hash, err
}

// isText reports whether data can go as text. An empty file cannot: GitHub takes an
// entry without text for one to delete.
func isText(data []byte) bool {
	return len(data) > 0 && len(data) <= maxInline && utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

func checkFiles(files []File) error {
	if len(files) == 0 || len(files) > maxFiles {
		return messaging.Refuse("A commit has from 1 to %d files.", maxFiles)
	}

	size, paths := 0, map[string]bool{}

	for _, file := range files {
		if !isPath(file.Path) {
			return messaging.Refuse("%q is not a path in a repository. Write it like docs/index.html.", file.Path)
		}

		if paths[file.Path] {
			return messaging.Refuse("%s is in the commit twice.", file.Path)
		}

		paths[file.Path] = true
		size += len(file.Data)
	}

	if size > maxCommit {
		return messaging.Refuse("The files are larger than %d MB together.", maxCommit/megabyte)
	}

	return nil
}

func isPath(path string) bool {
	if strings.ContainsAny(path, "\\\x00\n") {
		return false
	}

	for part := range strings.SplitSeq(path, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}

	return true
}
