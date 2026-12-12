package vm

import "context"

// Brief is each VM's configuration, for writing run reports.
func (s *Service) Brief(context.Context) any {
	out := []map[string]any{}
	for _, v := range s.views() {
		out = append(out, map[string]any{"name": v.Name, "os": v.OS, "memory_mb": v.RAM, "state": v.State})
	}
	return out
}

// Dirs are the folders where the VMs' files are, and the images in the optical drives.
func (s *Service) Dirs() (out []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.list {
		out = append(out, v.Dir)
		if v.ISO != "" {
			out = append(out, v.ISO)
		}
	}
	return out
}
