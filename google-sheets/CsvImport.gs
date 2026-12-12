const CSV_IMPORT_SHEET = 'Импорт CSV';
const CSV_IMPORT_HEADERS = ['Строка CSV', 'Причина'];
const CSV_DIALOG_MAX_BYTES = 1024 * 1024;
const CSV_IMPORT_UNCONFIRMED = 'Не удалось подтвердить результат импорта. Часть строк могла сохраниться. ' +
  'Перед повторной отправкой проверьте список расходов через API.';

function importCashCraftCsv(base64) {
  let result;
  try {
    if (typeof base64 !== 'string') throw new CashCraftError('Выберите один CSV-файл.');
    if (base64.length > 4 * Math.ceil(CSV_DIALOG_MAX_BYTES / 3)) {
      throw new CashCraftError('Размер CSV-файла превышает 1 МиБ.');
    }
    const bytes = base64 ? Utilities.base64Decode(base64) : [];
    if (bytes.length === 0) throw new CashCraftError('Файл пуст.');
    if (bytes.length > CSV_DIALOG_MAX_BYTES) throw new CashCraftError('Размер CSV-файла превышает 1 МиБ.');

    result = cashCraftRequest_('/api/transactions/import.csv', {
      method: 'post', bytes, expectedStatus: 200, write: true, unconfirmed: CSV_IMPORT_UNCONFIRMED,
    });
    if (!isCashCraftImportResult_(result)) throw new CashCraftError(CSV_IMPORT_UNCONFIRMED);
  } catch (error) {
    return {ok: false, message: cashCraftErrorMessage_(error, 'Не удалось выполнить импорт CSV.')};
  }

  try {
    withCashCraftLock_(LockService.getDocumentLock(), () => writeCashCraftImportResult_(result));
    return {ok: true, accepted: result.accepted, rejected: result.rejected};
  } catch (_) {
    return {
      ok: true, accepted: result.accepted, rejected: result.rejected, errors: result.errors,
      message: 'Импорт завершён, но лист «Импорт CSV» не обновился. Ниже результат текущего запроса. ' +
        'Повторно загружать файл не нужно.',
    };
  }
}

function isCashCraftImportResult_(result) {
  if (!result || !Number.isSafeInteger(result.accepted) || result.accepted < 0 ||
      !Number.isSafeInteger(result.rejected) || result.rejected < 0 ||
      !Array.isArray(result.errors) || result.errors.length !== result.rejected) return false;

  return result.errors.every((row, index, errors) => row && Number.isSafeInteger(row.line) && row.line >= 2 &&
    (index === 0 || row.line > errors[index - 1].line) && typeof row.error === 'string' && row.error.trim());
}

function writeCashCraftImportResult_(result) {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  const sheet = book.getSheetByName(CSV_IMPORT_SHEET) || book.insertSheet(CSV_IMPORT_SHEET);
  const values = [
    ['Принято', result.accepted],
    ['Отклонено', result.rejected],
    CSV_IMPORT_HEADERS,
    ...result.errors.map(row => [row.line, row.error]),
  ];

  const lastRow = Math.max(sheet.getLastRow(), values.length);
  const maxRows = sheet.getMaxRows();
  if (lastRow > maxRows) sheet.insertRowsAfter(maxRows, lastRow - maxRows);
  // Clear the previous result's tail in the same update.
  while (values.length < lastRow) values.push(['', '']);
  SpreadsheetApp.flush();
  writeCashCraftRaw_(book, sheet, 'A1:B' + lastRow, values);
}
