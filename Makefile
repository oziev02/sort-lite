BINARY=sort-lite

.PHONY: all build run run-num run-month run-human vet lint clean

all: build

build:
	go build -o $(BINARY) .

# Примеры запуска
run: build
	./$(BINARY) -k 2 -n data.tsv

run-num: build
	./$(BINARY) -k 2 -n -r data.tsv

run-month: build
	./$(BINARY) -k 3 -M data.tsv

run-human: build
	./$(BINARY) -k 2 -h sizes.tsv

# Анализ
vet:
	go vet ./...

lint:
	golint ./...

# Очистка
clean:
	rm -f $(BINARY)
