package env

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var (
	TLS_VERIFY = os.Getenv("TLS_VERIFY") == "true"
	DEBUG      = os.Getenv("DEBUG") == "true"
)

// ExpandWithEnv updates string variables to their corresponding environment values.
// If the variables does not exist, they're set to empty strings.
func ExpandWithEnv(variables ...*string) {
	for _, variable := range variables {
		if variable == nil {
			continue
		}
		*variable = os.Getenv(strings.TrimPrefix(*variable, "$"))
	}
}

// EnvType is a type that can be used as a type for environment variables.
type EnvType interface {
	~string | ~int | ~bool | ~float64 | time.Duration | ~rune
}

// GetEnvOrDefault returns the value of the environment variable or the default value if the variable is not set.
// in requested type.
func GetEnvOrDefault[T EnvType](key string, defaultValue T) T {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	if _, ok := any(defaultValue).(time.Duration); ok {
		durationVal, err := time.ParseDuration(value)
		if err != nil {
			return defaultValue
		}
		return any(durationVal).(T)
	}

	// switch on the kind rather than the type, so that named types such as
	// `type Mode string` are parsed like their underlying type
	var result T
	resultValue := reflect.ValueOf(&result).Elem()
	switch resultValue.Kind() {
	case reflect.String:
		resultValue.SetString(value)
	case reflect.Int:
		intVal, err := strconv.Atoi(value)
		if err != nil {
			return defaultValue
		}
		resultValue.SetInt(int64(intVal))
	case reflect.Bool:
		boolVal, err := strconv.ParseBool(value)
		if err != nil {
			return defaultValue
		}
		resultValue.SetBool(boolVal)
	case reflect.Float64:
		floatVal, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return defaultValue
		}
		resultValue.SetFloat(floatVal)
	default:
		return defaultValue
	}
	return result
}
