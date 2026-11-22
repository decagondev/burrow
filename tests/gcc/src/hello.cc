// hello.cc - C++ in the toolchain's list (W30): libstdc++'s strings,
// containers, algorithms, exceptions and iostreams.
#include <algorithm>
#include <iostream>
#include <map>
#include <stdexcept>
#include <string>
#include <vector>

static int parse(const std::string &s) {
    if (s.empty())
        throw std::invalid_argument("empty");
    return std::stoi(s);
}

int main() {
    std::vector<std::string> words{"burrow", "gcc", "musl", "nucleus"};
    std::sort(words.begin(), words.end(), [](auto &a, auto &b) { return a.size() < b.size(); });
    std::map<std::string, int> len;
    for (auto &w : words)
        len[w] = static_cast<int>(w.size());
    int caught = 0;
    try {
        parse("");
    } catch (const std::invalid_argument &) {
        caught = 1;
    }
    std::cout << "g++: " << words.front() << " " << len["nucleus"] << " " << parse("42") << " caught " << caught << "\n";
    return 0;
}
