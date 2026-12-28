package clogd_test

import (
	"fmt"

	clogd "github.com/clogd/clogd-go"
)

func Example() {
	config, err := clogd.Load(
		[]string{"LOG=stderr: warning, app=debug, !app.health"},
		clogd.Options{Separator: "."},
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	filter, _ := config.Filter("stderr")
	fmt.Println(filter.MayAllow(5, "app.orders"), filter.MayAllow(21, "app.health.probe"))
	// Output: true false
}

func ExampleConfigError() {
	_, err := clogd.Load([]string{"LOG_STDERR=warnig"}, clogd.Options{})
	fmt.Println(err)
	// Output:
	// the logging configuration has 1 error:
	// - E_UNKNOWN_LEVEL in LOG_STDERR: The first word of a directive must be a level. (warnig)
}
