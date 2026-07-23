GO ?= go

all: sender receiver

sender:
	$(GO) build -o sender ./cmd/sender

receiver:
	$(GO) build -o receiver ./cmd/receiver

clean:
	rm -f sender receiver

.PHONY: all sender receiver clean
