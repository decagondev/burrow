/* plugin.c - a shared object for the dlopen case of the C++ list
 * (W30-S04): one function and one counter, found by name with dlsym.
 * Docs: docs/04-plan/waves/WAVE-30-gcc.md (S04). */
static int calls;

int plugin_twice(int x)
{
    calls++;
    return 2 * x;
}

int plugin_calls(void)
{
    return calls;
}
