package main

import (
	"fmt"
	"os"

	"rtcvpn-client/client"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Println("Uso: ./client <mi-telefono> <telefono-servidor>")
		fmt.Println("Ejemplo: ./client 5355551234 5355555678")
		return
	}
	phone := os.Args[1]
	serverPhone := os.Args[2]
	if err := client.Run(phone, serverPhone, "127.0.0.1:1080"); err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
}
