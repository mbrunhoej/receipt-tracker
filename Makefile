# The backend services run side by side on this machine, so they reach each other on localhost.
export GATEWAY_URL ?= http://localhost:8000

# Where the nginx container finds the backend services: this container's own address when
# running inside the dev container, otherwise the Docker host.
SERVICES_HOST := $(shell if [ -f /.dockerenv ]; then hostname -i | cut -d' ' -f1; else echo host-gateway; fi)

# The secret that lets authorization-server look up users in user-manager. It is made once, for this
# machine only. A SERVICE_KEY that is already in the environment goes before it.
SERVICE_KEY_FILE := $(CURDIR)/.local/service-key

install:
	cd src/common && go mod download
	cd src/services/gateway && go mod download
	cd src/services/authorization-server && go mod download
	cd src/services/config-store && go mod download
	cd src/services/file-vault && go mod download
	cd src/services/receipt-manager && go mod download
	cd src/services/user-manager && go mod download

ensure-logs-directory:
	mkdir -p logs

# ln fails if the file exists, so when two run at once, both services still get the same key.
ensure-service-key:
	@if [ -z "$$SERVICE_KEY" ] && [ ! -s "$(SERVICE_KEY_FILE)" ]; then \
		umask 077; \
		mkdir -p "$(dir $(SERVICE_KEY_FILE))" && \
		new=$$(mktemp "$(SERVICE_KEY_FILE).XXXXXX") || exit 1; \
		od -An -v -tx1 -N32 /dev/urandom | tr -d ' \n' > "$$new"; \
		ln "$$new" "$(SERVICE_KEY_FILE)" 2>/dev/null; \
		rm -f "$$new"; \
		if [ ! -s "$(SERVICE_KEY_FILE)" ]; then \
			echo "Could not create $(SERVICE_KEY_FILE). If it exists and is empty, delete it."; \
			exit 1; \
		fi; \
	fi

ensure-database:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-database)" ]; then \
		echo "Starting existing Postgres container..."; \
		docker start receipt-tracker-database; \
	else \
		echo "Creating and starting Postgres container..."; \
		docker run --name receipt-tracker-database \
			-e POSTGRES_PASSWORD=postgres \
			-e POSTGRES_USER=postgres \
			-e POSTGRES_DB=postgres \
			-p 5432:5432 \
			-d postgres:15; \
	fi
	@attempts=0; \
	until docker exec receipt-tracker-database pg_isready -h localhost -U postgres >/dev/null 2>&1; do \
		attempts=$$((attempts + 1)); \
		if [ $$attempts -ge 60 ]; then \
			echo "Postgres did not become ready; see: docker logs receipt-tracker-database"; \
			exit 1; \
		fi; \
		sleep 1; \
	done

ensure-object-storage:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-rustfs)" ]; then \
		echo "Starting existing RustFS container..."; \
		docker start receipt-tracker-rustfs; \
	else \
		echo "Creating and starting RustFS container..."; \
		docker run --name receipt-tracker-rustfs \
			-e RUSTFS_ACCESS_KEY=minioadmin \
			-e RUSTFS_SECRET_KEY=minioadmin \
			-e RUSTFS_CONSOLE_ENABLE=true \
			-p 9000:9000 -p 9001:9001 \
			-d rustfs/rustfs:1.1.0; \
	fi
	@attempts=0; \
	until docker exec receipt-tracker-rustfs curl -fs http://localhost:9000/health/ready >/dev/null 2>&1; do \
		attempts=$$((attempts + 1)); \
		if [ $$attempts -ge 30 ]; then \
			echo "RustFS did not become ready; see: docker logs receipt-tracker-rustfs"; \
			exit 1; \
		fi; \
		sleep 1; \
	done
	@echo "Creating bucket"
	@docker exec -e RC_HOST_local=http://minioadmin:minioadmin@localhost:9000 receipt-tracker-rustfs \
		rc bucket create local/receipt-tracker --ignore-existing

ensure-cache:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-valkey)" ]; then \
		echo "Starting existing Valkey container..."; \
		docker start receipt-tracker-valkey; \
	else \
		echo "Creating and starting Valkey container..."; \
		docker run --name receipt-tracker-valkey \
			-p 6379:6379 \
			-d valkey/valkey:latest; \
	fi

ensure-environment:
	make ensure-logs-directory
	make ensure-database
	make ensure-object-storage
	make ensure-cache

close-database:
	@if [ "$$(docker ps -q -f name=receipt-tracker-database)" ]; then \
		echo "Stopping Postgres container..."; \
		docker stop receipt-tracker-database; \
		docker rm receipt-tracker-database; \
	fi

close-object-storage:
	@if [ "$$(docker ps -q -f name=receipt-tracker-rustfs)" ]; then \
		echo "Stopping RustFS container..."; \
		docker stop receipt-tracker-rustfs; \
		docker rm receipt-tracker-rustfs; \
	fi

close-cache:
	@if [ "$$(docker ps -q -f name=receipt-tracker-valkey)" ]; then \
		echo "Stopping Valkey container..."; \
		docker stop receipt-tracker-valkey; \
		docker rm receipt-tracker-valkey; \
	fi

ensure-go:
	@command -v go >/dev/null || { \
		echo "Go is not installed. Rebuild the dev container, or install the version in the go.mod files."; \
		exit 1; \
	}

build-gateway: ensure-go
	@cd src/services/gateway && go build -o bin/gateway ./src

# close-services finds the process by this exact command line.
run-gateway: build-gateway
	@cd src/services/gateway && \
		export SERVICES_FILE_PATH=../../../deploy/local/gateway/services.yaml && \
		exec bin/gateway 2>&1

run-landing-page:
	@cd src/services/landing-page && \
	if [ ! "$$(docker ps -q -f name=receipt-tracker-landing-page)" ]; then \
		echo "Building landing-page container..."; \
		docker build . -t receipt-tracker-landing-page:latest --no-cache; \
		echo "Starting landing-page container..."; \
		docker run --name receipt-tracker-landing-page \
			-p 8180:8080 \
			-p 127.0.0.1:8190:9090 \
			receipt-tracker-landing-page; \
	fi

close-landing-page:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-landing-page)" ]; then \
		echo "Stopping landing-page container..."; \
		docker stop receipt-tracker-landing-page; \
		docker rm receipt-tracker-landing-page; \
	fi

run-reverse-proxy:
	@cd deploy/local/nginx && \
		if [ ! "$$(docker ps -q -f name=receipt-tracker-nginx)" ]; then \
			echo "Building nginx container..." && \
			docker build . -t receipt-tracker-nginx:latest --no-cache && \
			echo "Starting nginx container..." && \
			docker run --name receipt-tracker-nginx \
			  -p 8080:80 \
			  --add-host python-services:$(SERVICES_HOST) \
			  --add-host host.docker.internal:host-gateway \
			  receipt-tracker-nginx; \
		fi

close-reverse-proxy:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-nginx)" ]; then \
		echo "Stopping nginx container..."; \
		docker stop receipt-tracker-nginx; \
		docker rm receipt-tracker-nginx; \
	fi

build-file-vault: ensure-go
	@cd src/services/file-vault && go build -o bin/file-vault ./src

# close-services finds the process by this exact command line.
run-file-vault: build-file-vault
	@cd src/services/file-vault && \
		exec bin/file-vault 2>&1

build-authorization-server: ensure-go
	@cd src/services/authorization-server && go build -o bin/authorization-server ./src

# close-services finds the process by this exact command line.
run-authorization-server: build-authorization-server ensure-service-key
	@cd src/services/authorization-server && \
		export SERVICE_KEY="$${SERVICE_KEY:-$$(cat "$(SERVICE_KEY_FILE)")}" && \
		exec bin/authorization-server 2>&1

build-config-store: ensure-go
	@cd src/services/config-store && go build -o bin/config-store ./src

# close-services finds the process by this exact command line.
run-config-store: build-config-store
	@cd src/services/config-store && \
		exec bin/config-store 2>&1

build-receipt-manager: ensure-go
	@cd src/services/receipt-manager && go build -o bin/receipt-manager ./src

# close-services finds the process by this exact command line.
run-receipt-manager: build-receipt-manager
	@cd src/services/receipt-manager && \
		exec bin/receipt-manager 2>&1

build-user-manager: ensure-go
	@cd src/services/user-manager && go build -o bin/user-manager ./src

# close-services finds the process by this exact command line.
run-user-manager: build-user-manager ensure-service-key
	@cd src/services/user-manager && \
		export SERVICE_KEY="$${SERVICE_KEY:-$$(cat "$(SERVICE_KEY_FILE)")}" && \
		exec bin/user-manager 2>&1

# The services are built first, so that a build error shows here and not only in their logs.
run-solution:
	@make build-gateway build-config-store build-authorization-server build-file-vault build-receipt-manager build-user-manager
	@make ensure-environment ensure-service-key
	@make close-services close-reverse-proxy close-landing-page
	@make run-gateway > logs/gateway.log 2>&1 </dev/null &
	@make run-config-store > logs/config-store.log 2>&1 </dev/null &
	@make run-file-vault > logs/file-vault.log 2>&1 </dev/null &
	@make run-authorization-server > logs/authorization-server.log 2>&1 </dev/null &
	@make run-receipt-manager > logs/receipt-manager.log 2>&1 </dev/null &
	@make run-user-manager > logs/user-manager.log 2>&1 </dev/null &
	@make run-landing-page > logs/landing-page.log 2>&1 </dev/null &
	@make run-reverse-proxy > logs/nginx.log 2>&1 </dev/null &
	@make wait-for-solution

# Checks from inside nginx, so this also proves that nginx can reach the services.
wait-for-solution:
	@echo "Waiting for the services..."; \
	attempts=0; failed=""; \
	for target in \
		gateway=http://python-services:8000/ \
		config-store=http://127.0.0.1/api/config-store/ \
		file-vault=http://127.0.0.1/api/file-vault/ \
		authorization-server=http://127.0.0.1/api/authorization-server/ \
		user-manager=http://127.0.0.1/api/user-manager/ \
		receipt-manager=http://127.0.0.1/api/receipt-manager/ \
		landing-page=http://127.0.0.1/; do \
		name=$${target%%=*}; url=$${target#*=}; \
		until docker exec receipt-tracker-nginx wget -q -T 5 -O /dev/null "$$url" 2>/dev/null; do \
			attempts=$$((attempts + 1)); \
			if [ $$attempts -ge 90 ]; then break; fi; \
			sleep 1; \
		done; \
		if [ $$attempts -ge 90 ]; then \
			echo "  $$name did not respond, see logs/$$name.log"; failed=yes; attempts=85; \
		else \
			echo "  $$name is up"; \
		fi; \
	done; \
	if [ "$$failed" ]; then exit 1; fi; \
	echo "Receipt Tracker is running on http://localhost:8080"

# Stops only the backend services started from this project's src/services folder.
close-services:
	@pids=""; \
	for pid in $$(pgrep -f '^(bin/gateway|bin/config-store|bin/authorization-server|bin/file-vault|bin/receipt-manager|bin/user-manager)$$'); do \
		case "$$(readlink /proc/$$pid/cwd)" in \
			$(CURDIR)/src/services/*) pids="$$pids $$pid";; \
		esac; \
	done; \
	if [ -n "$$pids" ]; then \
		echo "Stopping backend services..."; \
		kill $$pids; \
		for i in $$(seq 10); do \
			running=""; \
			for pid in $$pids; do \
				if kill -0 $$pid 2>/dev/null; then running=yes; fi; \
			done; \
			if [ -z "$$running" ]; then break; fi; \
			sleep 1; \
		done; \
	fi

cleanup:
	make close-services
	make close-reverse-proxy
	make close-landing-page
	make close-database
	make close-object-storage
	make close-cache

psql:
	@docker exec -it receipt-tracker-database psql -U postgres -d postgres