package server

// Registry data (the Configuration state's Registry Data packets) for each version. The blobs
// are captured from the vanilla server by tools/captureregistry: one for clients without the
// vanilla core pack (full values) and one for clients that have it (names only). Each blob is
// a series of length-prefixed packets, sent as is.
