package vm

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
