# Makefile - the M34 demo's build (W34-S07): `make` builds hello with gcc
# and runs it (Geany's Make, Shift+F9, shows both in its Compiler tab).
# Never writes outside this directory.
all: hello
	./hello

hello: hello.c msg.h
	gcc -Wall -O2 -o hello hello.c

clean:
	rm -f hello
