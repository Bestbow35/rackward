// Command widgetsdoc prints docs/widgets.md from the widget catalog
// (`make widgets-doc`).
package main

import (
	"fmt"

	"github.com/Bestbow35/rackward/internal/widgets"
)

func main() { fmt.Print(widgets.Markdown()) }
