/* burrowext.c - a Python C extension of the wave's own (W30-S05), built
 * on Burrow by pip through setuptools with /opt/gcc's gcc and imported by
 * the dynamic python3: functions with arguments and errors, a type with
 * methods, module state, and a call back into Python.
 * Docs: docs/04-plan/waves/WAVE-30-gcc.md (S05). */
#define PY_SSIZE_T_CLEAN
#include <Python.h>
#include <stdint.h>

/* fnv1a(bytes) -> int: the 32-bit FNV-1a hash of a bytes object. */
static PyObject *fnv1a(PyObject *self, PyObject *args)
{
    Py_buffer buf;
    if (!PyArg_ParseTuple(args, "y*", &buf))
        return NULL;
    uint32_t h = 2166136261u;
    const unsigned char *p = buf.buf;
    for (Py_ssize_t i = 0; i < buf.len; i++) {
        h ^= p[i];
        h *= 16777619u;
    }
    PyBuffer_Release(&buf);
    return PyLong_FromUnsignedLong(h);
}

/* fib(n) -> int, ValueError below 0. */
static PyObject *fib(PyObject *self, PyObject *args)
{
    long n;
    if (!PyArg_ParseTuple(args, "l", &n))
        return NULL;
    if (n < 0) {
        PyErr_SetString(PyExc_ValueError, "fib of a negative number");
        return NULL;
    }
    unsigned long long a = 0, b = 1;
    for (long i = 0; i < n; i++) {
        unsigned long long t = a + b;
        a = b;
        b = t;
    }
    return PyLong_FromUnsignedLongLong(a);
}

/* apply(f, xs) -> list: f called on every item, from C. */
static PyObject *apply(PyObject *self, PyObject *args)
{
    PyObject *f, *xs;
    if (!PyArg_ParseTuple(args, "OO", &f, &xs))
        return NULL;
    PyObject *it = PyObject_GetIter(xs);
    if (!it)
        return NULL;
    PyObject *out = PyList_New(0), *x;
    while (out && (x = PyIter_Next(it))) {
        PyObject *y = PyObject_CallOneArg(f, x);
        Py_DECREF(x);
        if (!y || PyList_Append(out, y) < 0)
            Py_CLEAR(out);
        Py_XDECREF(y);
    }
    Py_DECREF(it);
    return PyErr_Occurred() ? (Py_XDECREF(out), NULL) : out;
}

typedef struct {
    PyObject_HEAD
    long count;
} Counter;

static PyObject *counter_add(Counter *self, PyObject *args)
{
    long n = 1;
    if (!PyArg_ParseTuple(args, "|l", &n))
        return NULL;
    self->count += n;
    return PyLong_FromLong(self->count);
}

static PyMethodDef counter_methods[] = {
    {"add", (PyCFunction)counter_add, METH_VARARGS, "add n (default 1), return the count"},
    {NULL, NULL, 0, NULL},
};

static PyTypeObject CounterType = {
    PyVarObject_HEAD_INIT(NULL, 0)
    .tp_name = "burrowext.Counter",
    .tp_basicsize = sizeof(Counter),
    .tp_flags = Py_TPFLAGS_DEFAULT,
    .tp_new = PyType_GenericNew,
    .tp_methods = counter_methods,
    .tp_doc = "a count kept in C",
};

static PyMethodDef methods[] = {
    {"fnv1a", fnv1a, METH_VARARGS, "32-bit FNV-1a of bytes"},
    {"fib", fib, METH_VARARGS, "the n-th Fibonacci number"},
    {"apply", apply, METH_VARARGS, "call f on every item of xs"},
    {NULL, NULL, 0, NULL},
};

static struct PyModuleDef module = {
    PyModuleDef_HEAD_INIT, "burrowext", "a C extension built on Burrow", -1, methods,
};

PyMODINIT_FUNC PyInit_burrowext(void)
{
    if (PyType_Ready(&CounterType) < 0)
        return NULL;
    PyObject *m = PyModule_Create(&module);
    if (!m)
        return NULL;
    if (PyModule_AddObjectRef(m, "Counter", (PyObject *)&CounterType) < 0 ||
        PyModule_AddStringConstant(m, "built_on", "burrow") < 0) {
        Py_DECREF(m);
        return NULL;
    }
    return m;
}
