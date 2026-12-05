package syscpu

// tree.go - the files of devices/system/cpu and devices/system/node for n
// CPUs online, as paths below /sys and their contents. Pure: the caller
// writes them into its tree (cmd/kernel/syscpu.go). Never a file for a CPU
// past n, a cache CPUID did not describe, or a node past 0.

import (
	"fmt"
	"path"
)

const (
	cpuDir  = "devices/system/cpu"
	nodeDir = "devices/system/node"
)

// Tree is the directories (parents first) and files for n CPUs.
func Tree(n int, caches []Cache) (dirs []string, files map[string]string) {
	if n < 1 {
		n = 1
	}
	all := List(0, n-1) + "\n"
	files = map[string]string{
		cpuDir + "/possible": all, cpuDir + "/present": all, cpuDir + "/online": all, cpuDir + "/offline": "\n",
		nodeDir + "/possible": "0\n", nodeDir + "/online": "0\n", nodeDir + "/has_cpu": "0\n",
		nodeDir + "/has_memory": "0\n", nodeDir + "/has_normal_memory": "0\n",
		nodeDir + "/node0/cpulist": all, nodeDir + "/node0/cpumap": Map(n, 0, n-1) + "\n",
		nodeDir + "/node0/distance": "10\n",
	}
	dirs = []string{cpuDir, nodeDir + "/node0"}
	for cpu := 0; cpu < n; cpu++ {
		base := fmt.Sprintf("%s/cpu%d", cpuDir, cpu)
		dirs = append(dirs, base)
		for i, c := range caches {
			dir := fmt.Sprintf("%s/cache/index%d", base, i)
			dirs = append(dirs, dir)
			for name, text := range cacheFiles(c, n, cpu) {
				files[path.Join(dir, name)] = text + "\n"
			}
		}
	}
	return dirs, files
}

// cacheFiles is one cache's files as cpu sees it: its sharers are the CPUs
// numbered with it in groups of SharedBy (at most n).
func cacheFiles(c Cache, n, cpu int) map[string]string {
	group := min(max(c.SharedBy, 1), n)
	first := cpu / group * group
	last := min(first+group, n) - 1
	return map[string]string{
		"level": fmt.Sprint(c.Level), "type": c.Type, "size": fmt.Sprintf("%dK", c.SizeBytes()/1024),
		"coherency_line_size": fmt.Sprint(c.LineBytes), "ways_of_associativity": fmt.Sprint(c.Ways),
		"number_of_sets": fmt.Sprint(c.Sets), "physical_line_partition": fmt.Sprint(c.Partitions),
		"shared_cpu_list": List(first, last), "shared_cpu_map": Map(n, first, last), "id": fmt.Sprint(cpu / group),
	}
}
