package manager

import (
	"github.com/lengzhao/pluginkit"
	"sync"
)

var register = sync.OnceFunc(func() { pluginkit.Register(Kind, New); pluginkit.Register(ServiceKind, newService) })

// Register enables the optional command and service kinds, not any command route.
func Register() { register() }
func init()     { Register() }
