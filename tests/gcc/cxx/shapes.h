// shapes.h - the C++ list's shared library (W30-S04): classes with
// virtual functions defined in libshapes.so and called from cxxlist.cc,
// so vtables, typeinfo and a static counter cross a shared object.
// Docs: docs/04-plan/waves/WAVE-30-gcc.md (S04).
#pragma once
#include <memory>
#include <string>

struct Shape {
    virtual ~Shape() = default;
    virtual double area() const = 0;
    virtual std::string name() const = 0;
};

std::unique_ptr<Shape> make_square(double side);
std::unique_ptr<Shape> make_rect(double w, double h);
int shapes_made();
