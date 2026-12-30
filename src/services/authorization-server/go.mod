module authorization-server

go 1.27.0

toolchain go1.27.5

require (
	common v0.0.0
	github.com/golang-jwt/jwt/v5 v5.4.0
	github.com/redis/go-redis/v9 v9.24.1
	golang.org/x/crypto v0.62.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace common => ../../common
