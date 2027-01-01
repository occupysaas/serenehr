package bamboohr

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// File is one of somebody, without what is in it.
type File struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OriginalName string `json:"originalName"`
	Size         int64  `json:"size"`
	// Created is a time as in RFC 3339, or empty.
	Created string `json:"created"`
	Shared  bool   `json:"shared"`
}

// FileCategory is one with the files that somebody has in it.
type FileCategory struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Files []File `json:"files"`
}

// fileTime is how long one file can take. The answer of our server has a minute more.
const fileTime = 4 * time.Minute

// files reads the list of what somebody has. hidden says that there is no category that the key may
// see, which BambooHR doesn't tell from a person without files.
func (c *Client) files(ctx context.Context, site, key, person string) (all []FileCategory, hidden bool, err error) {
	var answer struct {
		Categories []struct {
			ID, Name any
			Files    []struct {
				ID, Name, OriginalFileName, Size, DateCreated, ShareWithEmployee any
			}
		}
	}
	err = c.get(ctx, site, key, "v1/employees/"+person+"/files/view", nil, &answer)
	if slices.Contains([]string{"forbidden", "missing"}, reasonOf(err)) {
		return []FileCategory{}, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	all = []FileCategory{}
	for _, from := range answer.Categories {
		category := FileCategory{text(from.ID), text(from.Name), []File{}}
		for _, one := range from.Files {
			f := File{ID: text(one.ID), Name: text(one.Name), OriginalName: text(one.OriginalFileName), Shared: text(one.ShareWithEmployee) == "yes"}
			f.Size, err = strconv.ParseInt(text(one.Size), 10, 64)
			if !personPattern.MatchString(f.ID) || err != nil || f.Size < 0 {
				return nil, false, unreadable()
			}
			for _, form := range []string{time.RFC3339, "2006-01-02T15:04:05-0700"} {
				if at, err := time.Parse(form, text(one.DateCreated)); err == nil {
					f.Created = at.UTC().Format(time.RFC3339)
				}
			}
			category.Files = append(category.Files, f)
		}
		if !personPattern.MatchString(category.ID) {
			return nil, false, unreadable()
		}
		all = append(all, category)
	}
	return all, false, nil
}

// File reads what is in a file of somebody, if that isn't more than most.
func (c *Client) File(ctx context.Context, site, key, person, file string, most int64) ([]byte, error) {
	res, cancel, err := c.open(ctx, site, key, "v1/employees/"+person+"/files/"+file, nil, "*/*", fileTime)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if int64(len(data)) > most {
		return nil, refused(http.StatusUnprocessableEntity, "tooLarge", "The file is too large.")
	}
	if err != nil || res.ContentLength > int64(len(data)) {
		return nil, down(ctx)
	}
	return data, nil
}

// listFiles is for administrators, because names of files and categories can be medical before
// anybody here has said so.
func (s *Service) listFiles(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !v.User.Administrator {
		return httpapi.Fail(http.StatusForbidden, "Only administrators can import files.")
	}
	in, err := read(w, r, v)
	if err != nil {
		return err
	}
	if !personPattern.MatchString(in.Person) {
		return httpapi.Invalid(map[string]string{"person": "It must be BambooHR's id."})
	}
	all, hidden, err := s.Client.files(r.Context(), in.Site, in.Key, in.Person)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"categories": all, "hidden": hidden})
	return nil
}
