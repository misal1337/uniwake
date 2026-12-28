package main

// The window shows the devices grouped by console: groups in the order of their first device in the
// list, devices in list order within their group. web/app.js has the same logic for the page.

// groupOrder is the list as shown: for each group, the indexes of its devices.
func groupOrder(groups []string) [][]int {
	var out [][]int
	at := map[string]int{}
	for i, g := range groups {
		k, ok := at[g]
		if !ok {
			k = len(out)
			at[g] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], i)
	}
	return out
}

// moveOrder moves device i one place (step -1: up, 1: down) within its group, or its whole group past
// the next one. groups holds each device's group name. It returns the new order as indexes into the
// old list, or nil when there is nowhere to move to.
func moveOrder(groups []string, i, step int, whole bool) []int {
	shown := groupOrder(groups)
	for gi, g := range shown {
		for k, idx := range g {
			if idx != i {
				continue
			}
			if whole {
				if gi+step < 0 || gi+step >= len(shown) {
					return nil
				}
				shown[gi], shown[gi+step] = shown[gi+step], shown[gi]
			} else {
				if k+step < 0 || k+step >= len(g) {
					return nil
				}
				g[k], g[k+step] = g[k+step], g[k]
			}
			var out []int
			for _, g := range shown {
				out = append(out, g...)
			}
			return out
		}
	}
	return nil
}
