package fiber

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gofiber/fiber/v3"

	contractshttp "github.com/goravel/framework/contracts/http"
)

type DataResponse struct {
	code        int
	contentType string
	data        []byte
	instance    fiber.Ctx
}

func (r *DataResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	r.instance.Response().Header.SetContentType(r.contentType)
	return r.instance.Status(r.code).Send(r.data)
}

func (r *DataResponse) Abort() error {
	return r.Render()
}

type DownloadResponse struct {
	filename string
	filepath string
	instance fiber.Ctx
}

func (r *DownloadResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	// Attachment types the response from the name; clear it so the file server types the file.
	r.instance.Attachment(r.filename)
	r.instance.Response().Header.Del(fiber.HeaderContentType)

	return sendFile(r.instance, r.filepath)
}

type FileResponse struct {
	filepath string
	instance fiber.Ctx
}

func (r *FileResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	return sendFile(r.instance, r.filepath)
}

// osPathFS keeps fasthttp off its osFS branch, which rejects the colon of a Windows drive path.
type osPathFS struct{}

func (osPathFS) Open(name string) (fs.File, error) {
	path := filepath.FromSlash(name)
	if !filepath.IsAbs(path) {
		path = string(filepath.Separator) + path
	}

	// A colon past the drive letter names an NTFS stream; fasthttp's osFS rejects it too.
	if runtime.GOOS == "windows" && strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":") {
		return nil, fs.ErrNotExist
	}

	return os.Open(path)
}

// sendFile absolutizes because fiber skips that step when a file system is given.
func sendFile(ctx fiber.Ctx, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	return ctx.SendFile(abs, fiber.SendFile{FS: osPathFS{}})
}

type JsonResponse struct {
	code     int
	obj      any
	instance fiber.Ctx
}

func (r *JsonResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	return r.instance.Status(r.code).JSON(r.obj)
}

func (r *JsonResponse) Abort() error {
	return r.Render()
}

type NoContentResponse struct {
	code     int
	instance fiber.Ctx
}

func (r *NoContentResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	return r.instance.Status(r.code).Send(nil)
}

func (r *NoContentResponse) Abort() error {
	return r.Render()
}

type RedirectResponse struct {
	code     int
	location string
	instance fiber.Ctx
}

func (r *RedirectResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	return r.instance.Redirect().Status(r.code).To(r.location)
}

func (r *RedirectResponse) Abort() error {
	return r.Render()
}

type StringResponse struct {
	code     int
	format   string
	instance fiber.Ctx
	values   []any
}

func (r *StringResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	if len(r.values) == 0 {
		return r.instance.Status(r.code).SendString(r.format)
	}

	r.instance.Response().Header.SetContentType(r.format)
	return r.instance.Status(r.code).SendString(r.values[0].(string))
}

func (r *StringResponse) Abort() error {
	return r.Render()
}

type HtmlResponse struct {
	data     any
	instance fiber.Ctx
	view     string
}

func (r *HtmlResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	return r.instance.Render(r.view, r.data)
}

type StreamResponse struct {
	code     int
	instance fiber.Ctx
	writer   func(w contractshttp.StreamWriter) error
}

func (r *StreamResponse) Render() error {
	if invalidFiber(r.instance) {
		return nil
	}

	r.instance.Status(r.code)

	r.instance.RequestCtx().SetBodyStreamWriter(func(w *bufio.Writer) {
		// fasthttp runs this callback in another goroutine after Render has returned,
		// so the error must not be shared with Render.
		if err := r.writer(w); err != nil && LogFacade != nil {
			LogFacade.Error(err)
		}
	})

	return nil
}

// invalidFiber instance.RequestCtx() will be nil when the request is timeout,
// the request will panic if ctx.Response() is called in this situation.
func invalidFiber(instance fiber.Ctx) bool {
	return instance.RequestCtx() == nil
}
