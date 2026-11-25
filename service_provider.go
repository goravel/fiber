package fiber

import (
	"github.com/goravel/framework/contracts/binding"
	"github.com/goravel/framework/contracts/config"
	"github.com/goravel/framework/contracts/foundation"
	contractshttp "github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/log"
	"github.com/goravel/framework/contracts/validation"
	"github.com/goravel/framework/contracts/view"
)

const BindingRoute = "goravel.fiber.route"

var (
	App          foundation.Application
	ConfigFacade config.Config

	// LogFacade is the log facade assigned during Boot.
	//
	// Deprecated: Use App().MakeLog() instead.
	LogFacade log.Log

	// ValidationFacade is the validation facade assigned during Boot.
	//
	// Deprecated: Use App().MakeValidation() instead.
	ValidationFacade validation.Validation

	// ViewFacade is the view facade assigned during Boot.
	//
	// Deprecated: Use App().MakeView() instead.
	ViewFacade view.View
)

var _ foundation.ServiceProviderWithFlushState = (*ServiceProvider)(nil)

// resolveLogFacade returns the exported variable when it is set, so a mock
// keeps working. Otherwise it resolves the log facade from the application, and
// returns nil when the provider never registered.
func resolveLogFacade() log.Log {
	if LogFacade != nil {
		return LogFacade
	}
	if App == nil {
		return nil
	}

	return App.MakeLog()
}

// resolveValidationFacade follows the same order as resolveLogFacade.
func resolveValidationFacade() validation.Validation {
	if ValidationFacade != nil {
		return ValidationFacade
	}
	if App == nil {
		return nil
	}

	return App.MakeValidation()
}

// resolveViewFacade follows the same order as resolveLogFacade.
func resolveViewFacade() view.View {
	if ViewFacade != nil {
		return ViewFacade
	}
	if App == nil {
		return nil
	}

	return App.MakeView()
}

type ServiceProvider struct{}

func (r *ServiceProvider) Relationship() binding.Relationship {
	return binding.Relationship{
		Bindings: []string{
			BindingRoute,
		},
		Dependencies: []string{
			binding.Config,
			binding.Log,
			binding.Validation,
			binding.View,
		},
		ProvideFor: []string{
			binding.Route,
		},
	}
}

func (r *ServiceProvider) Register(app foundation.Application) {
	App = app

	app.BindWith(BindingRoute, func(app foundation.Application, parameters map[string]any) (any, error) {
		return NewRoute(app.MakeConfig(), parameters)
	})
}

func (r *ServiceProvider) Boot(app foundation.Application) {
	ConfigFacade = app.MakeConfig()
	LogFacade = app.MakeLog()
	ValidationFacade = app.MakeValidation()
	ViewFacade = app.MakeView()
}

// FlushState clears the route information, resets the global recover callback,
// and clears the deprecated facade variables. Boot assigns the variables again.
// A recover callback must be set from a provider Register or Boot, or from a
// builder callback, because those run again during the build.
func (r *ServiceProvider) FlushState(foundation.Application) {
	routes = make(map[string]map[string]contractshttp.Info)
	globalRecoverCallback = defaultRecoverCallback
	LogFacade = nil
	ValidationFacade = nil
	ViewFacade = nil
}
