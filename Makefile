install:
	pip install --upgrade pip
	find . -name requirements.txt -exec pip install -r {} \;
	pip install -e src/common

ensure-logs-directory:
	mkdir -p logs

ensure-database:
	if [ ! "$$(docker ps -q -f name=receipt-tracker-database)" ]; then \
		echo "Starting Postgres container..."; \
		docker run --name receipt-tracker-database \
			-e POSTGRES_PASSWORD=postgres \
			-e POSTGRES_USER=postgres \
			-e POSTGRES_DB=postgres \
			-p 5432:5432 \
			-d postgres:15; \
	fi

ensure-object-storage:
	@if [ "$$(docker ps -aq -f name=receipt-tracker-minio)" ]; then \
		echo "Starting existing MinIO container..."; \
		docker start receipt-tracker-minio; \
	else \
		echo "Creating and starting MinIO container..."; \
		docker run --name receipt-tracker-minio \
			-e MINIO_ROOT_USER=minioadmin \
			-e MINIO_ROOT_PASSWORD=minioadmin \
			-p 9000:9000 -p 9001:9001 \
			-d minio/minio server /data --console-address ":9001"; \
	fi
	@until docker exec receipt-tracker-minio curl -s http://localhost:9000/minio/health/ready >/dev/null; do \
		sleep 1; \
	done
	@echo "Configuring MinIO client and creating bucket"
	@docker exec receipt-tracker-minio /bin/sh -c '\
		mc alias set local http://localhost:9000 minioadmin minioadmin && \
		mc mb -p local/receipt-tracker || true'

ensure-cache:
	if [ ! "$$(docker ps -q -f name=receipt-tracker-valkey)" ]; then \
		echo "Starting Valkey container..."; \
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
	@if [ "$$(docker ps -q -f name=receipt-tracker-minio)" ]; then \
		echo "Stopping MinIO container..."; \
		docker stop receipt-tracker-minio; \
		docker rm receipt-tracker-minio; \
	fi

close-cache:
	@if [ "$$(docker ps -q -f name=receipt-tracker-valkey)" ]; then \
		echo "Stopping Valkey container..."; \
		docker stop receipt-tracker-valkey; \
		docker rm receipt-tracker-valkey; \
	fi

run-gateway:
	@cd src/services/gateway; \
		export SERVICES_FILE_PATH=../../../deploy/local/gateway/services.yaml; \
		python src/main.py 2>&1

run-landing-page:
	@cd src/services/landing-page && \
	if [ ! "$$(docker ps -q -f name=receipt-tracker-landing-page)" ]; then \
		echo "Building landing-page container..."; \
		docker build . -t receipt-tracker-landing-page:latest --no-cache; \
		echo "Starting landing-page container..."; \
		docker run --name receipt-tracker-landing-page \
			-p 8180:8080 \
			receipt-tracker-landing-page; \
	fi

close-landing-page:
	@if [ "$$(docker ps -q -f name=receipt-tracker-landing-page)" ]; then \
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
			  receipt-tracker-nginx; \
		fi

close-reverse-proxy:
	@if [ "$$(docker ps -q -f name=receipt-tracker-nginx)" ]; then \
		echo "Stopping nginx container..."; \
		docker stop receipt-tracker-nginx; \
		docker rm receipt-tracker-nginx; \
	fi

run-file-vault:
	@cd src/services/file-vault; \
		python src/main.py 2>&1

run-authorization-server:
	@cd src/services/authorization-server; \
		python src/main.py 2>&1

run-receipt-manager:
	@cd src/services/receipt-manager; \
		python src/main.py 2>&1

run-user-manager:
	@cd src/services/user-manager; \
		python src/main.py 2>&1

run-solution:
	@make ensure-environment
	@make run-gateway > logs/gateway.log &
	@make run-file-vault > logs/file-vault.log &
	@make run-authorization-server > logs/authorization-server.log &
	@make run-receipt-manager > logs/receipt-manager.log &
	@make run-user-manager > logs/user-manager.log &
	@make run-landing-page > logs/landing-page.log &
	@make run-reverse-proxy > logs/nginx.log &

cleanup:
	make close-reverse-proxy
	make close-landing-page
	make close-database
	make close-object-storage
	make close-cache

psql:
	@docker exec -it receipt-tracker-database psql -U postgres -d postgres