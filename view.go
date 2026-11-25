package fiber

import (
	"fmt"
	"html/template"
	"reflect"

	"github.com/gofiber/fiber/v3"
	contractshttp "github.com/goravel/framework/contracts/http"
	contractsession "github.com/goravel/framework/contracts/session"
	contractsview "github.com/goravel/framework/contracts/view"
)

type View struct {
	instance fiber.Ctx
	ctx      *Context
}

func NewView(instance fiber.Ctx, ctx *Context) *View {
	return &View{instance: instance, ctx: ctx}
}

func (receive *View) Make(view string, data ...any) contractshttp.Response {
	return receive.makeWith(resolveViewFacade(), view, data...)
}

func (receive *View) First(views []string, data ...any) contractshttp.Response {
	viewFacade := resolveViewFacade()
	for _, view := range views {
		if viewFacade.Exists(view) {
			return receive.makeWith(viewFacade, view, data...)
		}
	}

	panic("no view exists")
}

// makeWith renders view with the given view facade, so callers that already
// resolved it do not resolve it again.
func (receive *View) makeWith(viewFacade contractsview.View, view string, data ...any) contractshttp.Response {
	shared := viewFacade.GetShared()
	if receive.ctx != nil {
		if session, ok := receive.ctx.Value(sessionKey).(contractsession.Session); ok {
			token := session.Token()
			shared["csrf_token"] = token
			shared["csrf_field"] = template.HTML(
				fmt.Sprintf(`<input type="hidden" name="_token" value="%s" />`, template.HTMLEscapeString(token)),
			)
		}
	}
	if len(data) == 0 {
		return &HtmlResponse{shared, receive.instance, view}
	} else {
		dataType := reflect.TypeOf(data[0])
		switch dataType.Kind() {
		case reflect.Struct:
			dataMap := structToMap(data[0])
			for key, value := range dataMap {
				shared[key] = value
			}

			return &HtmlResponse{shared, receive.instance, view}
		case reflect.Map:
			fillShared(data[0], shared)

			return &HtmlResponse{data[0], receive.instance, view}
		default:
			panic(fmt.Sprintf("make %s view failed, data must be map or struct", view))
		}
	}
}

func structToMap(data any) map[string]any {
	res := make(map[string]any)
	modelType := reflect.TypeOf(data)
	modelValue := reflect.ValueOf(data)

	if modelType.Kind() == reflect.Pointer {
		modelType = modelType.Elem()
		modelValue = modelValue.Elem()
	}

	for i := 0; i < modelType.NumField(); i++ {
		if !modelType.Field(i).IsExported() {
			continue
		}
		dbColumn := modelType.Field(i).Name
		if modelValue.Field(i).Kind() == reflect.Pointer {
			if modelValue.Field(i).IsNil() {
				res[dbColumn] = nil
			} else {
				res[dbColumn] = modelValue.Field(i).Elem().Interface()
			}
		} else {
			res[dbColumn] = modelValue.Field(i).Interface()
		}
	}

	return res
}

func fillShared(data any, shared map[string]any) {
	dataValue := reflect.ValueOf(data)
	keys := dataValue.MapKeys()
	for key, value := range shared {
		exist := false
		for _, k := range keys {
			if k.String() == key {
				exist = true
				break
			}
		}
		if !exist {
			v := reflect.ValueOf(value)
			if !v.Type().AssignableTo(dataValue.Type().Elem()) {
				continue
			}

			dataValue.SetMapIndex(reflect.ValueOf(key), v)
		}
	}
}
