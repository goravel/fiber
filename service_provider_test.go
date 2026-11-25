package fiber

import (
	"reflect"
	"testing"

	contractshttp "github.com/goravel/framework/contracts/http"
	mocksconfig "github.com/goravel/framework/mocks/config"
	mocksfoundation "github.com/goravel/framework/mocks/foundation"
	mockslog "github.com/goravel/framework/mocks/log"
	mocksvalidation "github.com/goravel/framework/mocks/validation"
	mocksview "github.com/goravel/framework/mocks/view"
	"github.com/stretchr/testify/assert"
)

func TestServiceProvider_FlushState(t *testing.T) {
	preserveGlobals(t)

	tests := []struct {
		name    string
		flushes int
		setup   func(t *testing.T)
		expect  func(t *testing.T)
	}{
		{
			name:    "clears route information and resets the recover callback",
			flushes: 1,
			setup: func(t *testing.T) {
				routes = map[string]map[string]contractshttp.Info{
					"/a": {"GET": {Method: "GET", Path: "/a"}},
				}
				globalRecoverCallback = func(contractshttp.Context, any) {}
			},
			expect: func(t *testing.T) {
				assert.Equal(t, map[string]map[string]contractshttp.Info{}, routes)
				assert.True(t, isDefaultRecoverCallback(globalRecoverCallback))
			},
		},
		{
			name:    "is safe on empty state and when repeated",
			flushes: 2,
			setup: func(t *testing.T) {
				routes = make(map[string]map[string]contractshttp.Info)
				globalRecoverCallback = defaultRecoverCallback
			},
			expect: func(t *testing.T) {
				assert.Equal(t, map[string]map[string]contractshttp.Info{}, routes)
				assert.True(t, isDefaultRecoverCallback(globalRecoverCallback))
			},
		},
		{
			name:    "sets the deprecated facade variables to nil",
			flushes: 1,
			setup: func(t *testing.T) {
				LogFacade = mockslog.NewLog(t)
				ValidationFacade = mocksvalidation.NewValidation(t)
				ViewFacade = mocksview.NewView(t)
			},
			expect: func(t *testing.T) {
				assert.Nil(t, LogFacade)
				assert.Nil(t, ValidationFacade)
				assert.Nil(t, ViewFacade)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &ServiceProvider{}

			tt.setup(t)
			for range tt.flushes {
				provider.FlushState(nil)
			}

			tt.expect(t)
		})
	}
}

func TestServiceProvider_Boot(t *testing.T) {
	preserveGlobals(t)

	tests := []struct {
		name string
	}{
		{name: "assigns the facade variables again after a flush"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockConfig := mocksconfig.NewConfig(t)
			mockLog := mockslog.NewLog(t)
			mockValidation := mocksvalidation.NewValidation(t)
			mockView := mocksview.NewView(t)
			mockApp := mocksfoundation.NewApplication(t)
			mockApp.EXPECT().MakeConfig().Return(mockConfig).Once()
			mockApp.EXPECT().MakeLog().Return(mockLog).Once()
			mockApp.EXPECT().MakeValidation().Return(mockValidation).Once()
			mockApp.EXPECT().MakeView().Return(mockView).Once()

			provider := &ServiceProvider{}
			LogFacade = mockslog.NewLog(t)
			ValidationFacade = mocksvalidation.NewValidation(t)
			ViewFacade = mocksview.NewView(t)

			provider.FlushState(nil)
			assert.Nil(t, LogFacade)
			assert.Nil(t, ValidationFacade)
			assert.Nil(t, ViewFacade)

			provider.Boot(mockApp)

			assert.Same(t, mockConfig, ConfigFacade)
			assert.Same(t, mockLog, LogFacade)
			assert.Same(t, mockValidation, ValidationFacade)
			assert.Same(t, mockView, ViewFacade)
		})
	}
}

func TestResolveFacades(t *testing.T) {
	preserveGlobals(t)

	type facades struct {
		log        any
		validation any
		view       any
	}

	tests := []struct {
		name  string
		setup func(t *testing.T) facades
	}{
		{
			name: "returns nil when the application is nil and no mock is assigned",
			setup: func(t *testing.T) facades {
				App = nil
				LogFacade = nil
				ValidationFacade = nil
				ViewFacade = nil

				return facades{}
			},
		},
		{
			name: "prefers the exported variable",
			setup: func(t *testing.T) facades {
				mockLog := mockslog.NewLog(t)
				mockValidation := mocksvalidation.NewValidation(t)
				mockView := mocksview.NewView(t)
				App = nil
				LogFacade = mockLog
				ValidationFacade = mockValidation
				ViewFacade = mockView

				return facades{log: mockLog, validation: mockValidation, view: mockView}
			},
		},
		{
			name: "returns nil once flush removes the exported variable",
			setup: func(t *testing.T) facades {
				App = nil
				LogFacade = mockslog.NewLog(t)
				ValidationFacade = mocksvalidation.NewValidation(t)
				ViewFacade = mocksview.NewView(t)

				(&ServiceProvider{}).FlushState(nil)

				return facades{}
			},
		},
		{
			name: "resolves from the application when the variable is nil",
			setup: func(t *testing.T) facades {
				mockLog := mockslog.NewLog(t)
				mockValidation := mocksvalidation.NewValidation(t)
				mockView := mocksview.NewView(t)
				mockApp := mocksfoundation.NewApplication(t)
				mockApp.EXPECT().MakeLog().Return(mockLog).Once()
				mockApp.EXPECT().MakeValidation().Return(mockValidation).Once()
				mockApp.EXPECT().MakeView().Return(mockView).Once()
				App = mockApp
				LogFacade = nil
				ValidationFacade = nil
				ViewFacade = nil

				return facades{log: mockLog, validation: mockValidation, view: mockView}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := tt.setup(t)

			assert.Equal(t, want.log, resolveLogFacade())
			assert.Equal(t, want.validation, resolveValidationFacade())
			assert.Equal(t, want.view, resolveViewFacade())
		})
	}
}

// preserveGlobals restores the package globals that FlushState and Boot change to their
// current values when the test ends.
func preserveGlobals(t *testing.T) {
	t.Helper()

	prevApp, prevConfig, prevLog, prevValidation, prevView := App, ConfigFacade, LogFacade, ValidationFacade, ViewFacade
	prevRoutes, prevRecoverCallback := routes, globalRecoverCallback
	t.Cleanup(func() {
		App, ConfigFacade, LogFacade, ValidationFacade, ViewFacade = prevApp, prevConfig, prevLog, prevValidation, prevView
		routes, globalRecoverCallback = prevRoutes, prevRecoverCallback
	})
}

func isDefaultRecoverCallback(callback func(ctx contractshttp.Context, err any)) bool {
	return reflect.ValueOf(callback).Pointer() == reflect.ValueOf(defaultRecoverCallback).Pointer()
}
