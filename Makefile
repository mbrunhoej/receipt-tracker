
install:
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

ensure-environment:
	make ensure-logs-directory
	make ensure-database

close-database:
	if [ "$$(docker ps -q -f name=receipt-tracker-database)" ]; then \
		echo "Stopping Postgres container..."; \
		docker stop receipt-tracker-database; \
		docker rm receipt-tracker-database; \
	fi

cleanup:
	make close-database

run-file-vault:
	make ensure-environment
	cd src/services/file-vault; \
	python src/main.py > ../../../logs/file-vault.log 2>&1
