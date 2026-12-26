// Package render turns a design spec and a prepared document into SVG pages,
// a PDF, or PNG pages, using the bundled Typst binary. No browser involved.
//
// Safety: the Typst entrypoint and component library are fixed and embedded
// in this binary. User content reaches Typst only as JSON data files, never
// as Typst source, so it cannot be executed.
package render

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/document"
)

//go:embed typst/main.typ typst/lib/*.typ
var typstFS embed.FS

type Format string

const (
	FormatSVG Format = "svg"
	FormatPDF Format = "pdf"
	FormatPNG Format = "png"
)

type Config struct {
	TypstBin    string        // path to the typst binary
	FontDir     string        // bundled fonts
	WorkDir     string        // where the library is unpacked and jobs run; temp dir if empty
	Timeout     time.Duration // per render; default 15s
	Concurrency int           // parallel renders; default NumCPU
	PNGPPI      int           // pixels per inch for PNG output; default 144
}

type Renderer struct {
	cfg  Config
	root string
	sem  chan struct{}
}

// New unpacks the Typst library and checks that the binary runs.
func New(cfg Config) (*Renderer, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = runtime.NumCPU()
	}
	if cfg.PNGPPI == 0 {
		cfg.PNGPPI = 144
	}
	if fonts, _ := filepath.Glob(filepath.Join(cfg.FontDir, "*.ttf")); len(fonts) == 0 {
		return nil, fmt.Errorf("no fonts in %s: run scripts/fetch-fonts.sh to download them", cfg.FontDir)
	}
	root := cfg.WorkDir
	if root == "" {
		var err error
		if root, err = os.MkdirTemp("", "invoice-studio-render-"); err != nil {
			return nil, err
		}
	}
	if err := unpack(root); err != nil {
		return nil, fmt.Errorf("unpack typst library: %w", err)
	}
	out, err := exec.Command(cfg.TypstBin, "--version").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("typst binary %q: %w (%s)", cfg.TypstBin, err, strings.TrimSpace(string(out)))
	}
	return &Renderer{cfg: cfg, root: root, sem: make(chan struct{}, cfg.Concurrency)}, nil
}

// Version returns the Typst version string.
func (r *Renderer) Version() string {
	out, _ := exec.Command(r.cfg.TypstBin, "--version").Output()
	return strings.TrimSpace(string(out))
}

func unpack(root string) error {
	return fs.WalkDir(typstFS, "typst", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(root, strings.TrimPrefix(path, "typst"))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := typstFS.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
}

// Element is a component's box on one page, in points from the page's top-left.
type Element struct {
	ID     string  `json:"id"`
	Page   int     `json:"page"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type PageSize struct {
	Width  float64 `json:"width" doc:"Points"`
	Height float64 `json:"height" doc:"Points"`
}

type Output struct {
	Pages    [][]byte  // SVG or PNG, one per page
	PDF      []byte    // PDF output
	Elements []Element // SVG output only
	PageSize PageSize
}

// ErrRender wraps Typst failures. The message is safe to show to users.
var ErrRender = errors.New("render failed")

// Render produces the requested format. For SVG it also returns element boxes
// for the editor canvas.
func (r *Renderer) Render(ctx context.Context, doc document.Data, spec design.Spec, format Format) (*Output, error) {
	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()

	jobRel, err := r.newJob(doc, spec)
	if err != nil {
		return nil, err
	}
	jobDir := filepath.Join(r.root, jobRel)
	defer func() { _ = os.RemoveAll(jobDir) }()

	out := &Output{PageSize: pageSize(spec)}
	switch format {
	case FormatPDF:
		dst := filepath.Join(jobDir, "out.pdf")
		if err := r.compile(ctx, jobRel, dst); err != nil {
			return nil, err
		}
		if out.PDF, err = os.ReadFile(dst); err != nil {
			return nil, err
		}
	case FormatSVG, FormatPNG:
		errc := make(chan error, 1)
		if format == FormatSVG {
			go func() {
				els, err := r.elements(ctx, jobRel, spec)
				out.Elements = els
				errc <- err
			}()
		} else {
			errc <- nil
		}
		compileErr := r.compile(ctx, jobRel, filepath.Join(jobDir, "out-{0p}."+string(format)))
		elementsErr := <-errc // always wait, so the job folder outlives the query
		if compileErr != nil {
			return nil, compileErr
		}
		if elementsErr != nil {
			return nil, elementsErr
		}
		if out.Pages, err = readPages(jobDir, string(format)); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown format %q", format)
	}
	return out, nil
}

var assetName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}\.(png|jpe?g|svg)$`)

const maxAssetBytes = 5 << 20

func (r *Renderer) newJob(doc document.Data, spec design.Spec) (string, error) {
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	rel := filepath.Join("jobs", hex.EncodeToString(id))
	dir := filepath.Join(r.root, rel)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Images: plain file names with an image extension only, written next to
	// the data files. A logo that points at a missing asset is dropped rather
	// than failing the render.
	for name, b := range doc.Assets {
		if !assetName.MatchString(name) || len(b) > maxAssetBytes {
			return "", fmt.Errorf("%w: asset %q is not an allowed image", ErrRender, name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return "", err
		}
	}
	if doc.Business.Logo != nil {
		if _, ok := doc.Assets[*doc.Business.Logo]; !ok {
			doc.Business.Logo = nil
		}
	}
	for name, v := range map[string]any{"data.json": doc, "design.json": spec} {
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return "", err
		}
	}
	return filepath.ToSlash(rel), nil
}

func (r *Renderer) baseArgs(jobRel string) []string {
	return []string{
		"--root", r.root,
		"--input", "job=" + jobRel,
		"--ignore-system-fonts", "--ignore-embedded-fonts",
		"--font-path", r.cfg.FontDir,
		"--creation-timestamp", "0",
		"--diagnostic-format", "short",
	}
}

func (r *Renderer) run(ctx context.Context, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, r.cfg.TypstBin, args...)
	cmd.Dir = r.root
	// Typst must never reach the network (packages) during a render.
	cmd.Env = []string{"PATH=", "TYPST_PACKAGE_PATH=" + filepath.Join(r.root, "no-packages"), "TYPST_PACKAGE_CACHE_PATH=" + filepath.Join(r.root, "no-packages")}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: timed out", ErrRender)
		}
		return nil, fmt.Errorf("%w: %s", ErrRender, cleanDiagnostics(stderr.String(), r.root))
	}
	return stdout.Bytes(), nil
}

func (r *Renderer) compile(ctx context.Context, jobRel, dst string) error {
	args := append([]string{"compile"}, r.baseArgs(jobRel)...)
	if strings.HasSuffix(dst, ".png") {
		args = append(args, "--ppi", fmt.Sprint(r.cfg.PNGPPI))
	}
	args = append(args, filepath.Join(r.root, "main.typ"), dst)
	_, err := r.run(ctx, args)
	return err
}

// Marker query: every component emits start/end positions and its width.
const elementQuery = `query(<is-el>).map(m => m.value).map(v => if "pos" in v { (id: v.id, edge: v.edge, page: v.pos.page, x: v.pos.x.pt(), y: v.pos.y.pt()) } else { (id: v.id, edge: v.edge, w: v.w.pt()) })`

type marker struct {
	ID   string  `json:"id"`
	Edge string  `json:"edge"`
	Page int     `json:"page"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
}

func (r *Renderer) elements(ctx context.Context, jobRel string, spec design.Spec) ([]Element, error) {
	args := append([]string{"eval"}, r.baseArgs(jobRel)...)
	args = append(args, "--in", filepath.Join(r.root, "main.typ"), elementQuery)
	raw, err := r.run(ctx, args)
	if err != nil {
		return nil, err
	}
	var ms []marker
	if err := json.Unmarshal(raw, &ms); err != nil {
		return nil, fmt.Errorf("%w: reading element positions: %v", ErrRender, err)
	}
	return boxes(ms, spec), nil
}

const ptPerMM = 72 / 25.4

func pageSize(spec design.Spec) PageSize {
	if spec.Page.Size == "letter" {
		return PageSize{Width: 612, Height: 792}
	}
	return PageSize{Width: 210 * ptPerMM, Height: 297 * ptPerMM}
}

// boxes turns start/end markers into one box per page an element touches.
func boxes(ms []marker, spec design.Spec) []Element {
	type acc struct {
		start, end *marker
		width      float64
	}
	byID := map[string]*acc{}
	var order []string
	for i := range ms {
		m := &ms[i]
		a, ok := byID[m.ID]
		if !ok {
			a = &acc{}
			byID[m.ID] = a
			order = append(order, m.ID)
		}
		switch m.Edge {
		case "start":
			a.start = m
		case "end":
			a.end = m
		case "width":
			a.width = m.W
		}
	}
	ps := pageSize(spec)
	top := spec.Page.Margins.Top * ptPerMM
	bottom := ps.Height - spec.Page.Margins.Bottom*ptPerMM
	var out []Element
	for _, id := range order {
		a := byID[id]
		if a.start == nil || a.end == nil {
			continue
		}
		for p := a.start.Page; p <= a.end.Page; p++ {
			y0, y1 := top, bottom
			if p == a.start.Page {
				y0 = a.start.Y
			}
			if p == a.end.Page {
				y1 = a.end.Y
			}
			out = append(out, Element{ID: id, Page: p, X: a.start.X, Y: y0, Width: a.width, Height: y1 - y0})
		}
	}
	return out
}

func readPages(dir, ext string) ([][]byte, error) {
	files, err := filepath.Glob(filepath.Join(dir, "out-*."+ext))
	if err != nil {
		return nil, err
	}
	sort.Strings(files) // zero-padded page numbers sort correctly
	pages := make([][]byte, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		pages = append(pages, b)
	}
	return pages, nil
}

// cleanDiagnostics strips internal paths from Typst errors.
func cleanDiagnostics(s, root string) string {
	s = strings.ReplaceAll(s, root+string(filepath.Separator), "")
	s = strings.TrimSpace(s)
	if len(s) > 2000 {
		s = s[:2000] + "…"
	}
	if s == "" {
		s = "unknown error"
	}
	return s
}
