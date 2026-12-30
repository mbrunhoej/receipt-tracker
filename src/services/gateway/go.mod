module gateway

go 1.27.0

toolchain go1.27.5

require (
	common v0.0.0
	go.yaml.in/yaml/v3 v3.0.6
)

replace common => ../../common
