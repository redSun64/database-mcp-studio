//go:build cgo

package oracle

// OCI is optional. Pure Go builds use go-ora.
import _ "github.com/godror/godror"
