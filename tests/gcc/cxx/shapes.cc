// shapes.cc - libshapes.so for the C++ list (W30-S04): two shapes behind
// the Shape interface and a count of those made, kept in the library.
// Docs: docs/04-plan/waves/WAVE-30-gcc.md (S04).
#include "shapes.h"

namespace {

int made = 0;

struct Square : Shape {
    explicit Square(double s) : side(s) { ++made; }
    double area() const override { return side * side; }
    std::string name() const override { return "square"; }
    double side;
};

struct Rect : Shape {
    Rect(double w, double h) : w(w), h(h) { ++made; }
    double area() const override { return w * h; }
    std::string name() const override { return "rect"; }
    double w, h;
};

}  // namespace

std::unique_ptr<Shape> make_square(double side) { return std::make_unique<Square>(side); }
std::unique_ptr<Shape> make_rect(double w, double h) { return std::make_unique<Rect>(w, h); }
int shapes_made() { return made; }
