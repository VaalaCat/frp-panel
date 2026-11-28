# FRP server v0.65.0

This package contains the three server source files from [fatedier/frp v0.65.0](https://github.com/fatedier/frp/tree/v0.65.0/server), under the included Apache 2.0 license. Other FRP packages continue to use the existing Go module.

The local changes retain and close the HTTP server, and close resources if server construction fails. Upstream leaves the HTTP listener open on shutdown and can leave earlier listeners open when a later listener fails, preventing entry restart and rollback.

When upgrading FRP, compare these files with the new upstream server package. Remove this copy when upstream releases the listeners correctly.
