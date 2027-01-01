package model

import "strings"

var junkSerials = map[string]bool{
	"": true, "0": true, "NONE": true, "N/A": true, "NA": true, "DEFAULT STRING": true,
	"TO BE FILLED BY O.E.M.": true, "SYSTEM SERIAL NUMBER": true, "0123456789": true,
}

// SerialKey is a serial number to compare by, "" for what boards say that have none.
func SerialKey(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if junkSerials[s] {
		return ""
	}
	return s
}
