// Serves a folder on port 8098 for the smoke test.
package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	log.Fatal(http.ListenAndServe("127.0.0.1:8098", http.FileServer(http.Dir(os.Args[1]))))
}
