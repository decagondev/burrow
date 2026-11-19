"""fail.py - a script that fails (W29-S02): python-smoke checks that the
traceback names this file, the line and the exception, and that the shell
sees exit status 1. Docs: docs/04-plan/waves/WAVE-29-python.md.
"""


def divide(a, b):
    return a / b


divide(1, 0)
