# Makefile - what Geany's Make (Shift+F9) runs beside hello.c (W34-S05): it
# builds hello and runs it, so its line shows in Geany's Compiler tab, and
# keeps a copy in made.txt for the shell (and the host's census) to read.
# Never writes outside this directory.
all:
	gcc -Wall -o hello hello.c
	./hello | tee made.txt
