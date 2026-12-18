package syscpu

// tree.go - the files of devices/system/cpu and devices/system/node for n
// CPUs online, as paths below /sys and their contents. Pure: the caller
// writes them into its tree (cmd/kernel/syscpu.go). Never a file for a CPU
// past n, a cache CPUID did not describe, or a node past 0. Since W52-S02
// each CPU has topology/ too (Firefox reads core_cpus): one package, and a
// core's threads are the CPUs that share its level-1 data cache.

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
		dirs = append(dirs, base, base+"/topology")
		for name, text := range topologyFiles(caches, n, cpu) {
			files[base+"/topology/"+name] = text + "\n"
		}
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

// topologyFiles are cpu's topology/ files: its core's threads (those
// sharing its level-1 data cache, CPUID's group) and the one package.
func topologyFiles(caches []Cache, n, cpu int) map[string]string {
	threads := 1
	for _, c := range caches {
		if c.Level == 1 && c.Type != "Instruction" {
			threads = min(max(c.SharedBy, 1), n)
		}
	}
	first := cpu / threads * threads
	last := min(first+threads, n) - 1
	core, pkg := List(first, last), List(0, n-1)
	coreMap, pkgMap := Map(n, first, last), Map(n, 0, n-1)
	return map[string]string{
		"core_id": fmt.Sprint(cpu / threads), "physical_package_id": "0", "die_id": "0", "cluster_id": "0",
		"core_cpus": coreMap, "core_cpus_list": core, "thread_siblings": coreMap, "thread_siblings_list": core,
		"package_cpus": pkgMap, "package_cpus_list": pkg, "core_siblings": pkgMap, "core_siblings_list": pkg,
		"die_cpus": pkgMap, "die_cpus_list": pkg, "cluster_cpus": coreMap, "cluster_cpus_list": core,
	}
}
