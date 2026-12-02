package fiber

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/logger"
	fiberrecover "github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/goravel/framework/contracts/config"
	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"
	contractsview "github.com/goravel/framework/contracts/view"
	frameworkmiddleware "github.com/goravel/framework/http/middleware"
	"github.com/goravel/framework/support"
	"github.com/goravel/framework/support/color"
	supporthttp "github.com/goravel/framework/support/http"
	"github.com/goravel/framework/support/json"
	"github.com/goravel/framework/support/str"
	"github.com/spf13/cast"
)

// map[domain+path]map[method]info
var routes = make(map[string]map[string]contractshttp.Info)

var globalRecoverCallback func(ctx contractshttp.Context, err any) = defaultRecoverCallback

// Route fiber route
// Route fiber 路由
type Route struct {
	route.Router
	config           config.Config
	driver           string
	fallback         contractshttp.HandlerFunc
	globalMiddleware []contractshttp.Middleware
	instance         *fiber.App
	appConfig        fiber.Config
	domains          []*domainRouter
	routeHandlers    []fiber.Handler // what every route of a domain runs first: recover, logs and global middleware
	listenConfig     fiber.ListenConfig
	templateOnce     sync.Once
	templateErr      error
	templateCallback func() (fiber.Views, error) // configured callback, invoked by ensureTemplate(), not init()
	templateHolder   *viewsHolder                // lazily bound views, filled by ensureTemplate(), reused across init() re-runs
}

// Compile-time assertion that Route satisfies view.Compiler.
var _ contractsview.Compiler = (*Route)(nil)

// NewRoute creates new fiber route instance
// NewRoute 创建新的 fiber 路由实例
func NewRoute(config config.Config, parameters map[string]any) (*Route, error) {
	driver := cast.ToString(parameters["driver"])
	if driver == "" {
		return nil, errors.New("please set the fiber driver")
	}

	timeout := time.Duration(config.GetInt("http.request_timeout", 3)) * time.Second
	globalMiddleware := []contractshttp.Middleware{
		Timeout(timeout),
		Cors(),
		frameworkmiddleware.CheckForMaintenanceMode(),
	}

	route := &Route{
		config:           config,
		driver:           driver,
		globalMiddleware: globalMiddleware,
	}
	route.init(globalMiddleware)

	return route, nil
}

// Fallback set fallback handler
// Fallback 设置回退处理程序
func (r *Route) Fallback(handler contractshttp.HandlerFunc) {
	r.fallback = handler
}

// GetGlobalMiddleware gets global middleware
func (r *Route) GetGlobalMiddleware() []contractshttp.Middleware {
	return r.globalMiddleware
}

// GetRoutes get all routes
func (r *Route) GetRoutes() []contractshttp.Info {
	paths := []string{}
	for path := range routes {
		paths = append(paths, path)
	}

	sort.Strings(paths)
	methods := []string{contractshttp.MethodGet + "|" + contractshttp.MethodHead, contractshttp.MethodHead, contractshttp.MethodGet, contractshttp.MethodPost, contractshttp.MethodPut, contractshttp.MethodDelete, contractshttp.MethodPatch, contractshttp.MethodOptions, contractshttp.MethodAny, contractshttp.MethodResource, contractshttp.MethodStatic, contractshttp.MethodStaticFile, contractshttp.MethodStaticFS}

	var infos []contractshttp.Info
	for _, path := range paths {
		for _, method := range methods {
			if info, ok := routes[path][method]; ok {
				infos = append(infos, info)
			}
		}
	}

	return infos
}

// GlobalMiddleware set global middleware
// GlobalMiddleware 设置全局中间件
func (r *Route) GlobalMiddleware(middleware ...contractshttp.Middleware) {
	r.globalMiddleware = append(r.globalMiddleware, middleware...)
	r.init(r.globalMiddleware)
}

// Listen listen server
// Listen 监听服务器
func (r *Route) Listen(l net.Listener) error {
	if err := r.ensureTemplate(); err != nil {
		return err
	}

	r.registerFallback()
	r.outputRoutes()
	color.Green().Println("[HTTP] Listening on: " + str.Of(l.Addr().String()).Start("http://").String())

	listenConfig := r.listenConfig
	listenConfig.DisableStartupMessage = true
	return r.instance.Listener(l, listenConfig)
}

// ListenTLS listen TLS server
// ListenTLS 监听 TLS 服务器
func (r *Route) ListenTLS(l net.Listener) error {
	// ensureTemplate() is handled by ListenTLSWithCert.
	return r.ListenTLSWithCert(l, r.config.GetString("http.tls.ssl.cert"), r.config.GetString("http.tls.ssl.key"))
}

// ListenTLSWithCert listen TLS server with cert file and key file
// ListenTLSWithCert 使用证书文件和密钥文件监听 TLS 服务器
func (r *Route) ListenTLSWithCert(l net.Listener, certFile, keyFile string) error {
	if err := r.ensureTemplate(); err != nil {
		return err
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}

	tlsHandler := &fiber.TLSHandler{}
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{
			cert,
		},
		GetCertificate: tlsHandler.GetClientInfo,
	}

	r.registerFallback()
	r.outputRoutes()
	color.Green().Println("[HTTPS] Listening on: " + str.Of(l.Addr().String()).Start("https://").String())

	r.instance.SetTLSHandler(tlsHandler)

	listenConfig := r.listenConfig
	listenConfig.DisableStartupMessage = true
	return r.instance.Listener(tls.NewListener(l, tlsConfig), listenConfig)
}

func (r *Route) Info(name string) contractshttp.Info {
	routes := r.GetRoutes()

	for _, route := range routes {
		if route.Name == name {
			return route
		}
	}

	return contractshttp.Info{}
}

// Recover sets the global recover callback. Call it from a provider Register or
// Boot, or from a builder callback, because those run again during the build.
// A callback set once outside the build is lost on refresh, and the route then
// uses the default recovery.
func (r *Route) Recover(callback func(ctx contractshttp.Context, err any)) {
	globalRecoverCallback = callback
	r.init(r.globalMiddleware)
}

// Run run server
// Run 运行服务器
func (r *Route) Run(host ...string) error {
	if err := r.ensureTemplate(); err != nil {
		return err
	}

	if len(host) == 0 {
		defaultHost := r.config.GetString("http.host")
		defaultPort := r.config.GetString("http.port")
		if defaultPort == "" {
			return errors.New("port can't be empty")
		}
		completeHost := defaultHost + ":" + defaultPort
		host = append(host, completeHost)
	}

	r.registerFallback()
	r.outputRoutes()
	color.Green().Println("[HTTP] Listening on: " + str.Of(host[0]).Start("http://").String())

	listenConfig := r.listenConfig
	listenConfig.DisableStartupMessage = true
	return r.instance.Listen(host[0], listenConfig)
}

// RunTLS run TLS server
// RunTLS 运行 TLS 服务器
func (r *Route) RunTLS(host ...string) error {
	if len(host) == 0 {
		defaultHost := r.config.GetString("http.tls.host")
		defaultPort := r.config.GetString("http.tls.port")
		if defaultPort == "" {
			return errors.New("port can't be empty")
		}
		completeHost := defaultHost + ":" + defaultPort
		host = append(host, completeHost)
	}

	certFile := r.config.GetString("http.tls.ssl.cert")
	keyFile := r.config.GetString("http.tls.ssl.key")

	// ensureTemplate() is handled by RunTLSWithCert.
	return r.RunTLSWithCert(host[0], certFile, keyFile)
}

// RunTLSWithCert run TLS server with cert file and key file
// RunTLSWithCert 使用证书文件和密钥文件运行 TLS 服务器
func (r *Route) RunTLSWithCert(host, certFile, keyFile string) error {
	if err := r.ensureTemplate(); err != nil {
		return err
	}

	if host == "" {
		return errors.New("host can't be empty")
	}
	if certFile == "" || keyFile == "" {
		return errors.New("certificate can't be empty")
	}

	r.registerFallback()
	r.outputRoutes()
	color.Green().Println("[HTTPS] Listening on: " + str.Of(host).Start("https://").String())

	listenConfig := r.listenConfig
	listenConfig.DisableStartupMessage = true
	listenConfig.CertFile = certFile
	listenConfig.CertKeyFile = keyFile
	return r.instance.Listen(host, listenConfig)
}

// SetGlobalMiddleware sets global middleware
func (r *Route) SetGlobalMiddleware(middlewares []contractshttp.Middleware) {
	r.globalMiddleware = middlewares
	r.init(r.globalMiddleware)
}

// Shutdown gracefully shuts down the server
// Shutdown 优雅退出HTTP Server
func (r *Route) Shutdown(ctx ...context.Context) error {
	c := context.Background()
	if len(ctx) > 0 {
		c = ctx[0]
	}

	return r.instance.ShutdownWithContext(c)
}

// ServeHTTP serve http request (Not support)
// ServeHTTP 服务 HTTP 请求 (不支持)
func (r *Route) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	panic("not support")
}

// Test for unit test
// Test 用于单元测试
func (r *Route) Test(request *http.Request) (*http.Response, error) {
	if err := r.ensureTemplate(); err != nil {
		return nil, err
	}

	r.registerFallback()

	return r.instance.Test(request, fiber.TestConfig{Timeout: 0})
}

func (r *Route) init(globalMiddleware []contractshttp.Middleware) {
	var views fiber.Views
	template, ok := r.config.Get("http.drivers." + r.driver + ".template").(fiber.Views)
	if ok {
		views = template
	} else {
		if templateCallback, ok := r.config.Get("http.drivers." + r.driver + ".template").(func() (fiber.Views, error)); ok {
			// Deferred to ensureTemplate(): init() may run before providers boot, so
			// compiling now would miss their views and funcs (goravel/goravel#989).
			r.templateCallback = templateCallback
		}

		// fiber v3 copies Config.Views at fiber.New(), so a lazily bound holder is
		// passed and filled by ensureTemplate(). It is reused across init() re-runs
		// so compiled views survive an engine rebuild.
		if r.templateHolder == nil {
			r.templateHolder = &viewsHolder{}
		}
		views = r.templateHolder
	}

	immutable := r.config.GetBool(fmt.Sprintf("http.drivers.%s.immutable", r.driver), true)
	network := fiber.NetworkTCP
	prefork := r.config.GetBool(fmt.Sprintf("http.drivers.%s.prefork", r.driver), false)

	// Fiber not support prefork on dual stack
	// https://docs.gofiber.io/api/fiber#config
	if prefork {
		network = fiber.NetworkTCP4
	}

	var trustedProxies []string
	if trustedProxiesConfig, ok := r.config.Get(fmt.Sprintf("http.drivers.%s.trusted_proxies", r.driver)).([]string); ok {
		trustedProxies = trustedProxiesConfig
	}

	r.appConfig = fiber.Config{
		Immutable:      immutable,
		BodyLimit:      r.config.GetInt(fmt.Sprintf("http.drivers.%s.body_limit", r.driver), 4096) << 10,
		ReadBufferSize: r.config.GetInt(fmt.Sprintf("http.drivers.%s.header_limit", r.driver), 4096),
		JSONEncoder:    json.Marshal,
		JSONDecoder:    json.Unmarshal,
		Views:          views,
		ProxyHeader:    r.config.GetString(fmt.Sprintf("http.drivers.%s.proxy_header", r.driver), ""),
		TrustProxy:     r.config.GetBool(fmt.Sprintf("http.drivers.%s.enable_trusted_proxy_check", r.driver), false),
		TrustProxyConfig: fiber.TrustProxyConfig{
			Proxies: trustedProxies,
		},
	}
	instance := fiber.New(r.appConfig)

	r.listenConfig = fiber.ListenConfig{
		EnablePrefork:   prefork,
		ListenerNetwork: network,
	}

	debug := r.config.GetBool("app.debug", false)
	handlers := []fiber.Handler{
		fiberrecover.New(fiberrecover.Config{
			EnableStackTrace: debug,
		}),
	}

	if debug {
		handlers = append(handlers, logger.New(logger.Config{
			Format:     "[HTTP] ${time} | ${status} | ${latency} | ${ip} | ${method} | ${path}\n",
			TimeZone:   r.config.GetString("app.timezone", "UTC"),
			TimeFormat: "2006-01-02 15:04:05.000",
		}))
	}

	globalMiddleware = append([]contractshttp.Middleware{&recoverMiddleware{}}, globalMiddleware...)
	handlers = append(handlers, middlewaresToFiberHandlers(globalMiddleware)...)
	r.routeHandlers = handlers

	// First, so a request on a domain runs the handlers once, in the domain's
	// app, unless it falls back to the routes of any host.
	instance.Use(r.serveDomain)
	for _, handler := range handlers {
		instance.Use(handler)
	}

	group := NewGroup(
		r.config,
		instance,
		"",
		[]contractshttp.Middleware{},
		[]contractshttp.Middleware{},
	).(*Group)
	group.domains = r
	r.Router = group
	r.instance = instance
	r.domains = nil
	// The routes of a previous app are gone with it, so their Info is too.
	routes = make(map[string]map[string]contractshttp.Info)
}

// domainApp returns the app of the domain, creating it on first use, the
// handlers its routes run first, and the domain as the routes record it. A
// request the app has no route for falls back to the routes of any host.
// Domains that differ only in their parameter names share the app. An invalid
// domain panics, as an invalid route does.
func (r *Route) domainApp(domain string) (*fiber.App, []fiber.Handler, string) {
	parsed, err := supporthttp.ParseDomain(domain)
	if err != nil {
		panic(err)
	}

	var router *domainRouter
	for _, existing := range r.domains {
		if existing.domain.Key() == parsed.Key() {
			router = existing
			break
		}
	}

	if router == nil {
		config := r.appConfig
		config.ErrorHandler = domainErrorHandler
		router = &domainRouter{domain: parsed, app: fiber.New(config)}
		r.domains = append(r.domains, router)
	}

	// The handlers go on each route rather than the app, so they don't run
	// twice for a request that falls back to the routes of any host. The
	// domain's handler is first, so each route reads its own parameter names
	// and the global middleware finds the route's Info.
	return router.app, append([]fiber.Handler{domainHandler(parsed)}, r.routeHandlers...), parsed.String()
}

// serveDomain serves the request with the app of its domain: a domain without
// parameters first, then the ones with parameters in the order they were
// first registered. A request on no domain, or one its domain has no route for,
// goes on to the routes of any host.
func (r *Route) serveDomain(ctx fiber.Ctx) error {
	if len(r.domains) == 0 {
		return ctx.Next()
	}

	// The host Request().Host() reports, which a trusted proxy can forward.
	router := r.domainFor(ctx.Hostname())
	if router == nil || !router.serve(ctx.RequestCtx()) {
		return ctx.Next()
	}

	return nil
}

func (r *Route) domainFor(host string) *domainRouter {
	for _, router := range r.domains {
		if router.domain.HasParams() {
			continue
		}
		if _, ok := router.domain.Match(host); ok {
			return router
		}
	}
	for _, router := range r.domains {
		if !router.domain.HasParams() {
			continue
		}
		if _, ok := router.domain.Match(host); ok {
			return router
		}
	}

	return nil
}

// ensureTemplate compiles the view set once, from the configured callback or
// DefaultTemplate() when there is none or it returns nil views, into the
// viewsHolder bound at fiber.New(). It runs on
// CompileViews() or the first serve call, whichever comes first, so it sees every
// view and func registered during provider Boot. A compile error is sticky. A
// ready fiber.Views instance needs no holder and nothing to compile.
func (r *Route) ensureTemplate() error {
	if r.templateHolder == nil {
		return nil
	}

	r.templateOnce.Do(func() {
		var (
			views fiber.Views
			err   error
		)
		if r.templateCallback != nil {
			views, err = r.templateCallback()
		}
		// A callback returning no views falls back to the default set, as it did
		// when init() invoked the callback.
		if err == nil && views == nil {
			views, err = DefaultTemplate()
		}
		if err != nil {
			r.templateErr = err
			return
		}
		r.templateHolder.set(views)
	})

	return r.templateErr
}

// CompileViews implements view.Compiler; the framework calls it after every
// provider has booted so compile errors surface at startup.
func (r *Route) CompileViews() error {
	return r.ensureTemplate()
}

// outputRoutes output all routes
// outputRoutes 输出所有路由
func (r *Route) outputRoutes() {
	if r.config.GetBool("app.debug") && support.RuntimeMode != support.RuntimeArtisan && support.RuntimeMode != support.RuntimeTest {
		artisan := App.MakeArtisan()
		if artisan != nil {
			if err := artisan.Call("route:list"); err != nil {
				color.Errorln(fmt.Errorf("print route list failed: %w", err))
			}
		}
	}
}

func (r *Route) registerFallback() {
	if r.fallback == nil {
		return
	}

	r.instance.Use(func(ctx fiber.Ctx) error {
		if response := r.fallback(NewContext(ctx)); response != nil {
			return response.Render()
		}
		return nil
	})
}

func (r *Route) setMiddlewares(middlewares []fiber.Handler) {
	for _, middleware := range middlewares {
		r.instance.Use(middleware)
	}
}

func defaultRecoverCallback(ctx contractshttp.Context, err any) {
	resolveLogFacade().WithContext(ctx).Request(ctx.Request()).Error(err)
	ctx.Request().Abort(contractshttp.StatusInternalServerError)
}

type recoverMiddleware struct{}

func (m *recoverMiddleware) Signature() string {
	return "goravel:recover"
}

func (m *recoverMiddleware) Handle(ctx contractshttp.Context) {
	defer func() {
		if err := recover(); err != nil {
			globalRecoverCallback(ctx, err)
		}
	}()
	ctx.Request().Next()
}
