// cxxlist.cc - the C++ list's main program (W30-S04): exceptions across
// frames and threads, std::thread, std::async, atomics and a condition
// variable, std::filesystem in the working directory, iostreams and
// std::format, std::regex, std::variant, and shapes from a shared library
// (libshapes.so, shapes.cc) through virtual calls. Prints one "g++: ..."
// line per area, the same wherever it runs (tests/gcc/compare.py).
// Never touches files outside the working directory's "fsdir".
// Docs: docs/04-plan/waves/WAVE-30-gcc.md (S04).
#include <atomic>
#include <condition_variable>
#include <exception>
#include <filesystem>
#include <format>
#include <fstream>
#include <future>
#include <iomanip>
#include <iostream>
#include <map>
#include <memory>
#include <mutex>
#include <numeric>
#include <queue>
#include <regex>
#include <sstream>
#include <stdexcept>
#include <string>
#include <thread>
#include <variant>
#include <vector>

#include "shapes.h"

namespace fs = std::filesystem;

namespace {

int alive = 0;
struct Guard { Guard() { ++alive; } ~Guard() { --alive; } };

int deep(int n) {
    Guard g;
    if (n == 0) throw std::out_of_range("bottom");
    return deep(n - 1) + 1;
}

void exceptions() {
    std::string what;
    try { deep(5); } catch (const std::out_of_range& e) { what = e.what(); }
    std::exception_ptr from_thread;
    std::thread t([&] {
        try { throw std::runtime_error("thread"); } catch (...) { from_thread = std::current_exception(); }
    });
    t.join();
    std::string rethrown;
    try { std::rethrow_exception(from_thread); } catch (const std::exception& e) { rethrown = e.what(); }
    int nested = 0;
    try {
        try { throw std::logic_error("inner"); }
        catch (...) { std::throw_with_nested(std::runtime_error("outer")); }
    } catch (const std::exception& e) {
        nested = 1;
        try { std::rethrow_if_nested(e); } catch (const std::logic_error&) { nested = 2; }
    }
    std::cout << "g++: exceptions " << what << " " << alive << " left, " << rethrown
              << " rethrown, nested " << nested << "\n";
}

void threads() {
    std::mutex mu;
    long total = 0;
    std::vector<std::thread> ts;
    for (int k = 0; k < 4; k++)
        ts.emplace_back([&, k] {
            long part = 0;
            for (int i = k * 1000 + 1; i <= (k + 1) * 1000; i++) part += i;
            std::lock_guard<std::mutex> lock(mu);
            total += part;
        });
    for (auto& t : ts) t.join();
    std::vector<std::future<long>> fs;
    for (int k = 1; k <= 8; k++)
        fs.push_back(std::async(std::launch::async, [k] { return long(k) * k; }));
    long squares = 0;
    for (auto& f : fs) squares += f.get();
    std::atomic<int> counter{0};
    std::vector<std::jthread> js;
    for (int k = 0; k < 4; k++)
        js.emplace_back([&] { for (int i = 0; i < 10000; i++) counter.fetch_add(1, std::memory_order_relaxed); });
    js.clear();
    std::queue<int> q;
    std::condition_variable cv;
    bool done = false;
    long consumed = 0;
    std::thread consumer([&] {
        std::unique_lock<std::mutex> lock(mu);
        for (;;) {
            cv.wait(lock, [&] { return !q.empty() || done; });
            while (!q.empty()) { consumed += q.front(); q.pop(); }
            if (done) return;
        }
    });
    for (int i = 1; i <= 100; i++) { { std::lock_guard<std::mutex> lock(mu); q.push(i); } cv.notify_one(); }
    { std::lock_guard<std::mutex> lock(mu); done = true; }
    cv.notify_one();
    consumer.join();
    std::cout << "g++: threads sum " << total << " async " << squares << " atomic " << counter.load()
              << " queue " << consumed << "\n";
}

void filesystem() {
    fs::remove_all("fsdir");
    fs::create_directories("fsdir/a/b");
    for (int i = 1; i <= 3; i++) {
        std::ofstream("fsdir/a/f" + std::to_string(i) + ".txt") << std::string(i * 100, 'x');
    }
    fs::copy_file("fsdir/a/f3.txt", "fsdir/a/b/copy.txt");
    fs::rename("fsdir/a/f1.txt", "fsdir/a/b/moved.txt");
    fs::create_symlink("f2.txt", "fsdir/a/link");
    int files = 0;
    std::uintmax_t bytes = 0;
    for (auto& e : fs::recursive_directory_iterator("fsdir")) {
        if (e.is_regular_file() && !e.is_symlink()) { files++; bytes += e.file_size(); }
    }
    std::string target = fs::read_symlink("fsdir/a/link").string();
    bool newer = fs::last_write_time("fsdir/a/b/copy.txt") >= fs::last_write_time("fsdir/a/f2.txt");
    auto removed = fs::remove_all("fsdir");
    std::cout << "g++: filesystem " << files << " files " << bytes << " bytes, link to " << target
              << ", newer " << newer << ", " << removed << " removed, gone " << !fs::exists("fsdir") << "\n";
}

void streams() {
    std::ostringstream out;
    out << std::setw(6) << 42 << "|" << std::fixed << std::setprecision(3) << 3.14159 << "|"
        << std::hex << 255 << "|" << std::boolalpha << true;
    std::istringstream in("7 8.5 word");
    int i; double d; std::string w;
    in >> i >> d >> w;
    std::string f = std::format("{:>5}|{:.2f}|{:#x}|{}", "ab", 2.5, 48879, w);
    std::cout << "g++: streams [" << out.str() << "] " << i + d << " [" << f << "]\n";
}

void library() {
    std::regex date(R"((\d{4})-(\d{2})-(\d{2}))");
    std::smatch m;
    std::string s = "built 2026-11-22 on burrow";
    std::regex_search(s, m, date);
    std::string swapped = std::regex_replace(s, date, "$3/$2/$1");
    using V = std::variant<int, std::string, double>;
    std::vector<V> vs{1, std::string("two"), 3.5};
    std::string kinds;
    for (auto& v : vs)
        kinds += std::visit([](auto&& x) -> std::string {
            using T = std::decay_t<decltype(x)>;
            if constexpr (std::is_same_v<T, int>) return "i";
            else if constexpr (std::is_same_v<T, double>) return "d";
            else return "s";
        }, v);
    std::map<std::string, int> words;
    for (std::string w : {"b", "a", "b", "c", "b"}) words[w]++;
    std::cout << "g++: library " << m[1] << " [" << swapped << "] " << kinds << " b=" << words["b"] << "\n";
}

void shapes() {
    std::vector<std::unique_ptr<Shape>> all;
    all.push_back(make_square(3));
    all.push_back(make_rect(2, 5));
    double area = 0;
    std::string names;
    for (auto& sh : all) { area += sh->area(); names += sh->name(); names += " "; }
    std::cout << "g++: shapes " << names << "area " << area << " made " << shapes_made() << "\n";
}

}  // namespace

int main() {
    exceptions();
    threads();
    filesystem();
    streams();
    library();
    shapes();
    return 0;
}
