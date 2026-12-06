function sendCashCraftRow_(sheetName, headers, buildInput, path) {
  withCashCraftLock_(LockService.getDocumentLock(), () => {
    const book = SpreadsheetApp.getActiveSpreadsheet();
    const selection = book.getActiveRangeList();
    const ranges = selection ? selection.getRanges() : [];
    if (ranges.length !== 1 || ranges[0].getSheet().getName() !== sheetName ||
        ranges[0].getNumRows() !== 1 || ranges[0].getRow() < 2) {
      throw new CashCraftError('Выберите одну строку данных на листе «' + sheetName + '».');
    }

    const selected = ranges[0];
    const sheet = selected.getSheet();
    const row = selected.getRow();
    const actualHeaders = sheet.getRange(1, 1, 1, headers.length).getValues()[0];
    if (!headers.every((header, index) => actualHeaders[index] === header)) {
      throw new CashCraftError('Проверьте заголовки листа «' + sheetName + '» по шаблону CashCraft.');
    }

    const isExpense = sheetName === EXPENSE_SHEET;
    const values = sheet.getRange(row, 1, 1, headers.length).getValues()[0];
    if (isExpense && values[5] !== '') {
      throw new CashCraftError('У расхода уже есть ID. Для нового расхода заполните новую строку.');
    }

    let result;
    try {
      const input = buildInput(values, book.getSpreadsheetTimeZone());
      result = cashCraftRequest_(path, {method: 'post', json: input, expectedStatus: 201, write: true});
    } catch (error) {
      const message = cashCraftErrorMessage_(error, 'Не удалось обработать строку.');
      try {
        writeCashCraftRowResult_(book, sheet, row, isExpense, [message]);
      } catch (_) {
        throw new CashCraftError(message + '\nНе удалось обновить статус в таблице.');
      }
      return;
    }

    const output = ['Сохранено'];
    if (isExpense) {
      if (result && Number.isSafeInteger(result.id) && result.id > 0) {
        output.push(result.id);
      } else {
        output[0] = 'API подтвердил сохранение, но ID не получен. Проверьте список расходов перед повтором.';
      }
    }
    try {
      writeCashCraftRowResult_(book, sheet, row, isExpense, output);
    } catch (_) {
      const details = output.length === 2 ? ' ID расхода: ' + output[1] + '.' : '';
      throw new CashCraftError('API подтвердил сохранение, но строка результата не обновилась.' + details);
    }
  });
}

function writeCashCraftRowResult_(book, sheet, row, isExpense, values) {
  const status = (isExpense ? 'E' : 'C') + row;
  const range = values.length === 2 ? status + ':F' + row : status;
  writeCashCraftRaw_(book, sheet, range, [values]);
}

function expenseInput_([amount, category, description, date], timeZone) {
  return {
    amount: cashCraftPositiveNumber_(amount, 'Сумма'),
    category: cashCraftCategory_(category),
    description: String(description),
    date: cashCraftDate_(date, timeZone, 'Дата'),
  };
}

function budgetInput_([category, limit]) {
  return {category: cashCraftCategory_(category), limit: cashCraftPositiveNumber_(limit, 'Лимит')};
}

function cashCraftPositiveNumber_(value, label) {
  if (!Number.isFinite(value) || value <= 0) {
    throw new CashCraftError('«' + label + '»: введите положительное число в числовую ячейку.');
  }
  return value;
}

function cashCraftCategory_(value) {
  if (!isCashCraftCategory_(value)) throw new CashCraftError('Введите категорию текстом.');
  return value;
}

function isCashCraftCategory_(value) {
  // Go strings.TrimSpace uses Unicode White_Space, which differs from JavaScript trim().
  return typeof value === 'string' && /\P{White_Space}/u.test(value) && !/[\u0000\uD800-\uDFFF]/u.test(value);
}

function cashCraftDate_(value, timeZone, label) {
  const date = value instanceof Date && Number.isFinite(value.getTime())
    ? Utilities.formatDate(value, timeZone, 'yyyy-MM-dd')
    : value;
  if (typeof date === 'string' && date.length === 10 && /^\d{4}-\d{2}-\d{2}$/.test(date) &&
      !date.startsWith('0000')) {
    const parsed = new Date(date + 'T00:00:00Z');
    if (Number.isFinite(parsed.getTime()) && parsed.toISOString().slice(0, 10) === date) return date;
  }
  throw new CashCraftError('«' + label + '»: выберите календарную дату или введите YYYY-MM-DD.');
}
