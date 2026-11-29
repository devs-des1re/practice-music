package api

import "practice-music/api/packages"

func sheetReaderPath() string {
	manager := packageStore()
	if manager == nil {
		return ""
	}
	return manager.Program(packages.SheetReader, packages.SheetProgram)
}
