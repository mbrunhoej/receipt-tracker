
install:
	find . -name requirements.txt -exec pip install -r {} \;
	pip install -e src/common
