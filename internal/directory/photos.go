package directory

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // Formats that people upload.
	"image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
	_ "golang.org/x/image/bmp" // One more format.
	scale "golang.org/x/image/draw"
)

// sizes are the sides of the squares, by the names in BambooHR's API. The original is
// never larger than this.
var sizes = map[string]int{"original": 1024, "large": 340, "medium": 170, "small": 150, "xs": 50, "tiny": 20}

const (
	most      = 20 << 20 // bytes of a file
	mostSide  = 10000
	mostPixel = 50_000_000 // A small file can unpack to more than the memory.
)

// decoding lets only a few large pictures be in memory at a time.
var decoding = make(chan struct{}, 2)

// resize makes the photo in every size.
func resize(file []byte) (map[string][]byte, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil {
		return nil, httpapi.Fail(http.StatusUnsupportedMediaType, "The photo must be a JPEG, PNG, GIF or BMP file.")
	}
	w, h := config.Width, config.Height
	if w > mostSide || h > mostSide || w*h > mostPixel {
		return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The photo has too many pixels.")
	}
	if w-h > 1 || h-w > 1 || w < 150 || h < 150 {
		return nil, httpapi.Fail(http.StatusBadRequest, "The photo must be square, with at least 150 pixels on each side.")
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	from, _, err := image.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, httpapi.Fail(http.StatusBadRequest, "The photo is damaged.")
	}
	all := map[string][]byte{}
	for name, side := range sizes {
		if name == "original" {
			side = min(side, w)
		}
		to := image.NewRGBA(image.Rect(0, 0, side, side))
		// JPEG has no transparency.
		draw.Draw(to, to.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		scale.CatmullRom.Scale(to, to.Bounds(), from, from.Bounds(), draw.Over, nil)
		var data bytes.Buffer
		if err := jpeg.Encode(&data, to, &jpeg.Options{Quality: 88}); err != nil {
			return nil, err
		}
		all[name] = data.Bytes()
	}
	return all, nil
}

// uploaded reads the file from a form or from JSON.
func uploaded(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Header.Get("Content-Type") == "" {
		// BambooHR's PHP library sends a form without saying so. Its first line is the boundary.
		body := bufio.NewReader(r.Body)
		r.Body = struct {
			io.Reader
			io.Closer
		}{body, r.Body}
		start, _ := body.Peek(2 + 70 + 2) // dashes, the longest boundary, end of the line
		line, _, found := bytes.Cut(start, []byte("\r\n"))
		if boundary, dashes := bytes.CutPrefix(line, []byte("--")); found && dashes {
			kind = "multipart/form-data"
			r.Header.Set("Content-Type", mime.FormatMediaType(kind, map[string]string{"boundary": string(boundary)}))
		}
	}
	if kind != "multipart/form-data" {
		body, err := httpapi.ReadUpTo[struct {
			File string `json:"fileBase64"`
		}](w, r, most/3*4+1000)
		if err != nil {
			return nil, err
		}
		file, err := base64.StdEncoding.DecodeString(body.File)
		if err != nil || len(file) == 0 {
			return nil, httpapi.Invalid(map[string]string{"fileBase64": "It must be a file in Base64."})
		}
		return file, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, most+10000)
	form, err := r.MultipartReader()
	for err == nil {
		part, next := form.NextPart()
		if err = next; err != nil {
			break
		}
		if part.FormName() == "file" {
			var file []byte
			if file, err = io.ReadAll(part); err == nil {
				return file, nil
			}
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The photo is too large.")
	}
	return nil, httpapi.Invalid(map[string]string{"file": "It is missing."})
}

var photo = fields.Find("photoUrl")

// changeable finds the employee whose photo the viewer wants to change.
func (s *Service) changeable(r *http.Request, v *access.Viewer) (int64, error) {
	id, err := v.Find(r.Context(), s.DB, r.PathValue("employeeId"))
	if err == nil && v.Field(id, photo) < access.Edit {
		err = httpapi.Fail(http.StatusForbidden, "You don't have permission to change this photo.")
	}
	return id, err
}

func (s *Service) upload(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.changeable(r, v)
	if err != nil {
		return err
	}
	file, err := uploaded(w, r)
	if err != nil {
		return err
	}
	all, err := resize(file)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "UPDATE employees SET changed_at = now() WHERE id = $1", id); err != nil {
			return err
		}
		for size, data := range all {
			if _, err := tx.Exec(r.Context(), `INSERT INTO photos (employee_id, size, data, version) VALUES ($1, $2, $3, left(encode(sha256($4), 'hex'), 16))
				ON CONFLICT (employee_id, size) DO UPDATE SET data = excluded.data, version = excluded.version`, id, size, data, all["original"]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.Nothing(w, http.StatusCreated)
	return nil
}

func (s *Service) removePhoto(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	id, err := s.changeable(r, v)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(r.Context(), "WITH gone AS (DELETE FROM photos WHERE employee_id = $1) UPDATE employees SET changed_at = now() WHERE id = $1", id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) photo(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	size := r.PathValue("size")
	if sizes[size] == 0 {
		return httpapi.Fail(http.StatusNotFound, "This isn't a size. There are original, large, medium, small, xs and tiny.")
	}
	id, ok := httpapi.ParseID(r.PathValue("employeeId"))
	if !ok {
		return v.Hidden()
	}
	if v.Field(id, photo) < access.View {
		// The directory may still show it.
		list, err := s.read(r, v, []int64{id}, true)
		if err != nil {
			return err
		}
		if len(list.People) == 0 || !list.has("photoUrl") {
			return v.Hidden()
		}
	}
	var data []byte
	var version string
	err := s.DB.QueryRow(r.Context(), "SELECT data, version FROM photos WHERE employee_id = $1 AND size = $2", id, size).Scan(&data, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "Employee photo not found")
	}
	if err != nil {
		return err
	}
	// Browsers may keep it, but ask each time: access can end.
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Accept")
	if strings.HasPrefix(r.Header.Get("Accept"), "application/json") {
		httpapi.JSON(w, http.StatusOK, map[string]string{"mimeType": "image/jpeg", "fileBase64": base64.StdEncoding.EncodeToString(data)})
		return nil
	}
	tag := `"` + version + "-" + size + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(data)
	return nil
}
