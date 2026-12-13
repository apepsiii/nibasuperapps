package utils

import (
	"errors"
	"io"

	"github.com/xuri/excelize/v2"
)

const MaxWorkbookUploadSize = 15 << 20

// OpenBoundedWorkbook caps both the uploaded ZIP and the expanded workbook.
func OpenBoundedWorkbook(src io.Reader) (*excelize.File, error) {
	limited := &io.LimitedReader{R: src, N: MaxWorkbookUploadSize + 1}
	book, err := excelize.OpenReader(limited, excelize.Options{
		UnzipSizeLimit:    128 << 20,
		UnzipXMLSizeLimit: 16 << 20,
	})
	if limited.N == 0 || err != nil {
		if book != nil {
			_ = book.Close()
		}
		if limited.N == 0 {
			return nil, errors.New("ukuran Excel melebihi 15 MB")
		}
		return nil, err
	}
	return book, nil
}
