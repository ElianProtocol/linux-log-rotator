package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("Запуск ротации логов...")

	originalLog := "pinger_sync.log"
	backupLog := "backup_pinger.log"

	_, err := os.Stat(originalLog)

	if os.IsNotExist(err) {
		fmt.Printf("Файл %s не найден. Ротация не требуется.\n", originalLog)
		return
	}

	err = os.Rename(originalLog, backupLog)
	if err != nil {
		fmt.Println("Ошибка при переименования файла:", err)
		return
	}
	fmt.Printf("Старый лог успешно переименован в %s\n", backupLog)



	file, err := os.OpenFile(originalLog, os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Println("Ошибка при создании нового пустого лога:", err)
		return
	}
	defer file.Close()
	
	fmt.Printf("Создан новый пустой файл %s. Пингер может работать дальше!\n", originalLog)
}
