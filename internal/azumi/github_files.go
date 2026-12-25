package azumi

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/risinghq/botkit/internal/github"
	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

const shortHash = 7

type fileWritten struct {
	Path    string `about:"Where it goes in the repository, such as docs/index.html"`
	Content string `about:"The whole file"`
}

type filesWritten struct {
	repoAsked

	Files   []fileWritten `about:"All that belongs in one commit"`
	Message string        `about:"What changed and why, in one line"`
	Branch  string        `about:"The main one when left out"        optional:"true"`
}

type siteAsked struct {
	repoAsked

	Branch string `about:"The main one when left out"                 optional:"true"`
	Folder string `about:"Where the page is. The root when left out." choices:"/,/docs" optional:"true"`
}

type galleryAsked struct {
	repoAsked

	Title string `about:"The heading of the page" optional:"true"`
}

func (h hub) files() []module.Tool {
	return []module.Tool{{
		Name:        "commit_github_files",
		Description: "Write text files into a GitHub repository in one commit, such as a page or a readme. It replaces the files at those paths.",
		Place:       module.InBoth,
		Run:         module.Takes(h.commit),
	}, {
		Name: "publish_github_site",
		Description: "Publish a GitHub repository as a website and get its address. " +
			"For one that is published already, it returns the address and builds it again.",
		Place: module.InBoth,
		Run:   module.Takes(h.publish),
	}, {
		Name: "publish_stickers",
		Description: "Put all the stickers that you have on a web page: it commits them into a GitHub repository that exists, " +
			"and publishes it. Use it again to bring the page up to date.",
		Place: module.InBoth,
		Run:   module.Takes(h.publishStickers),
	}}
}

func (h hub) commit(ctx context.Context, req module.Request, asked filesWritten) (string, error) {
	name, err := github.NameOf(asked.Repo)
	if err != nil {
		return "", err
	}

	message := strings.TrimSpace(asked.Message)
	if message == "" {
		return "", messaging.Refuse("The commit needs a message.")
	}

	files := make([]github.File, 0, len(asked.Files))
	for _, one := range asked.Files {
		files = append(files, github.File{Path: one.Path, Data: []byte(one.Content)})
	}

	done, err := h.put(ctx, req, name, func(own *account) (github.Commit, error) {
		return own.client.Commit(ctx, name, asked.Branch, credited(ctx, req, message), files)
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Committed %s to the branch %s as %s: %s",
		counted(len(files), "file"), done.Branch, cut(done.Hash, shortHash), done.Link), nil
}

// credited is a commit message with who asked for it below.
func credited(ctx context.Context, req module.Request, message string) string {
	return message + "\n\n" + asker(ctx, req)
}

// put makes a commit as a change of the log.
func (h hub) put(
	ctx context.Context, req module.Request, name string, run func(own *account) (github.Commit, error),
) (github.Commit, error) {
	var done github.Commit

	err := h.change(ctx, req, change{action: commitFiles, repo: name}, func(own *account) (made, error) {
		var err error

		done, err = run(own)

		return made{detail: done.Link}, err
	})

	return done, err
}

func (h hub) publish(ctx context.Context, req module.Request, asked siteAsked) (string, error) {
	name, err := github.NameOf(asked.Repo)
	if err != nil {
		return "", err
	}

	site, err := h.build(ctx, req, name, asked.Branch, asked.Folder)
	if err != nil {
		return "", err
	}

	if site.IsNew {
		return "Published: " + site.URL + "\nIt opens in a minute or two.", nil
	}

	return "It was published already: " + site.URL + "\nThe last changes show in a minute or two.", nil
}

// build publishes a repository as a change of the log.
func (h hub) build(ctx context.Context, req module.Request, name, branch, folder string) (github.Site, error) {
	if folder == "" {
		folder = "/"
	}

	var site github.Site

	err := h.change(ctx, req, change{action: publishSite, repo: name}, func(own *account) (made, error) {
		var err error

		site, err = own.client.Publish(ctx, name, branch, folder)

		return made{detail: site.URL}, err
	})

	return site, err
}

func (h hub) publishStickers(ctx context.Context, req module.Request, asked galleryAsked) (string, error) {
	name, err := github.NameOf(asked.Repo)
	if err != nil {
		return "", err
	}

	err = h.checkGallery(ctx, name)
	if err != nil {
		return "", err
	}

	page, err := h.shelf.gallery(ctx, asked.Title, req.Message.Time)
	if err != nil {
		return "", err
	}

	_, err = h.put(ctx, req, name, func(own *account) (github.Commit, error) {
		return own.client.Commit(ctx, name, "", credited(ctx, req, "Update the stickers"), page.files)
	})
	if err != nil {
		return "", err
	}

	told := "Committed " + counted(page.shown, "sticker") + "."
	if page.left > 0 {
		told += " The page has no room for the " + counted(page.left, "older sticker") + "."
	}

	site, err := h.build(ctx, req, name, "", "")

	refusal, isRefusal := errors.AsType[*messaging.RefusalError](err)
	if isRefusal {
		return "", messaging.Refuse("%s The page is not published: %s", told, refusal.Text)
	}

	if err != nil {
		return "", err
	}

	return told + " They are at " + site.URL + " in a minute or two.", nil
}

// checkGallery refuses before the first of the two changes when the second is not
// allowed.
func (h hub) checkGallery(ctx context.Context, name string) error {
	own, err := h.load(ctx)
	if err != nil {
		return err
	}

	for _, action := range []string{commitFiles, publishSite} {
		err = h.check(ctx, own, change{action: action, repo: name})
		if err != nil {
			return err
		}
	}

	return nil
}
