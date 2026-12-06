const REPORT_HEADERS = ['Категория', 'Потрачено', 'Лимит', 'Использовано, %'];
const REPORT_FIRST_ROW = 5;
const REPORT_FIRST_CATEGORY_ROW = 7;
const REPORT_WHOLE_PERCENT_FORMAT = '0%';
const REPORT_FRACTIONAL_PERCENT_FORMAT = '0.0#%';

function updateCashCraftReport_() {
  withCashCraftLock_(LockService.getDocumentLock(), () => {
    const book = SpreadsheetApp.getActiveSpreadsheet();
    const sheet = book.getSheetByName(REPORT_SHEET);
    if (!sheet) throw new CashCraftError('Создайте лист «Отчёт» по шаблону CashCraft.');

    const [[start], [end]] = sheet.getRange('B1:B2').getValues();
    const timeZone = book.getSpreadsheetTimeZone();
    const from = cashCraftDate_(start, timeZone, 'С');
    const to = cashCraftDate_(end, timeZone, 'По');
    if (from > to) throw new CashCraftError('Дата «С» не может быть позже даты «По».');

    const path = '/api/reports/summary?format=full&from=' + from + '&to=' + to;
    const report = cashCraftRequest_(path, {method: 'get', expectedStatus: 200});
    const values = cashCraftReportValues_(report, from, to);
    const lastRow = Math.max(sheet.getLastRow(), REPORT_FIRST_ROW + values.length - 1);
    if (lastRow > sheet.getMaxRows() || sheet.getMaxColumns() < REPORT_HEADERS.length) {
      throw new CashCraftError('Для отчёта не хватает строк или столбцов. Расширьте лист «Отчёт» и повторите запрос.');
    }

    if (report.categories.length > 0) {
      // A single optional-decimal pattern would still show the separator on whole percentages.
      const formats = report.categories.map(({budget_usage_percent: percent}) => [
        percent === null || Number.isInteger(percent) ? REPORT_WHOLE_PERCENT_FORMAT : REPORT_FRACTIONAL_PERCENT_FORMAT,
      ]);
      sheet.getRange(REPORT_FIRST_CATEGORY_ROW, 4, formats.length, 1).setNumberFormats(formats);
      SpreadsheetApp.flush();
    }

    // Empty strings clear existing cells in the same RAW update; nulls would skip them.
    while (REPORT_FIRST_ROW + values.length <= lastRow) values.push(['', '', '', '']);
    writeCashCraftRaw_(book, sheet, 'A' + REPORT_FIRST_ROW + ':D' + lastRow, values);
    book.toast('Отчёт обновлён.', 'CashCraft');
  });
}

function cashCraftReportValues_(report, from, to) {
  const nonnegative = value => Number.isFinite(value) && value >= 0;
  const validCategory = row => {
    if (!row || !isCashCraftCategory_(row.category) || !nonnegative(row.spent)) return false;
    if (row.budget_limit === null) return row.budget_usage_percent === null;
    return Number.isFinite(row.budget_limit) && row.budget_limit > 0 && nonnegative(row.budget_usage_percent);
  };
  if (!report || report.from !== from || report.to !== to || !nonnegative(report.total) ||
      !Array.isArray(report.categories) || !report.categories.every(validCategory)) {
    throw new CashCraftError('API вернул некорректный полный отчёт. Предыдущий отчёт сохранён.');
  }

  const noBudget = 'нет бюджета';
  return [
    ['Общий итог', report.total, '', ''],
    REPORT_HEADERS,
    ...report.categories.map(row => [
      row.category,
      row.spent,
      row.budget_limit === null ? noBudget : row.budget_limit,
      row.budget_usage_percent === null ? noBudget : row.budget_usage_percent / 100,
    ]),
  ];
}
