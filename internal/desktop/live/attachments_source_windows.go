package live

import "os"

func openLocalAttachment(path string) (*os.File, error) { return os.Open(path) }

func openPickedAt(root *os.Root, name string) (*os.File, error) { return root.Open(name) }
