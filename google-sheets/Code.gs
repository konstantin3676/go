const EXPENSE_SHEET = 'Расходы';
const BUDGET_SHEET = 'Бюджеты';
const REPORT_SHEET = 'Отчёт';
const EXPENSE_HEADERS = ['Сумма', 'Категория', 'Описание', 'Дата', 'Статус', 'ID'];
const BUDGET_HEADERS = ['Категория', 'Лимит', 'Статус'];

function onOpen() {
  SpreadsheetApp.getUi().createMenu('CashCraft')
    .addItem('Зарегистрироваться', 'showCashCraftRegistration')
    .addItem('Подключиться', 'showCashCraftConnection')
    .addItem('Отправить расход', 'sendCashCraftExpense')
    .addItem('Обновить расходы', 'refreshCashCraftExpenses')
    .addItem('Отправить бюджет', 'sendCashCraftBudget')
    .addItem('Обновить бюджеты', 'refreshCashCraftBudgets')
    .addItem('Обновить отчёт', 'refreshCashCraftReport')
    .addItem('Импортировать CSV', 'showCashCraftCsvImport')
    .addItem('Экспортировать CSV', 'showCashCraftCsvExport')
    .addSeparator()
    .addItem('Отключиться', 'disconnectCashCraft')
    .addToUi();
}

function setupCashCraftTemplate() {
  const book = SpreadsheetApp.getActiveSpreadsheet();
  withCashCraftLock_(LockService.getDocumentLock(), () => {
    for (const [name, headers] of [[EXPENSE_SHEET, EXPENSE_HEADERS], [BUDGET_SHEET, BUDGET_HEADERS]]) {
      const sheet = book.getSheetByName(name) || book.insertSheet(name);
      if (sheet.getLastRow() !== 0) continue;
      sheet.getRange(1, 1, 1, headers.length).setValues([headers]).setFontWeight('bold');
      sheet.setFrozenRows(1);
      if (name === EXPENSE_SHEET) {
        sheet.getRange('B2:C').setNumberFormat('@');
        sheet.getRange('D2:D').setNumberFormat('yyyy-mm-dd');
      } else {
        sheet.getRange('A2:A').setNumberFormat('@');
      }
    }

    const report = book.getSheetByName(REPORT_SHEET) || book.insertSheet(REPORT_SHEET);
    if (report.getLastRow() === 0) {
      report.getRange('A1:A2').setValues([['С'], ['По']]);
      report.getRange('B1:B2').setNumberFormat('yyyy-mm-dd');
      report.getRange('A5').setValue('Общий итог');
      report.getRange('A6:D6').setValues([REPORT_HEADERS]).setFontWeight('bold');
      report.getRange('D' + REPORT_FIRST_CATEGORY_ROW + ':D').setNumberFormat(REPORT_WHOLE_PERCENT_FORMAT);
    }

    const csvImport = book.getSheetByName(CSV_IMPORT_SHEET) || book.insertSheet(CSV_IMPORT_SHEET);
    if (csvImport.getLastRow() === 0) {
      csvImport.getRange('A1:A2').setValues([['Принято'], ['Отклонено']]);
      csvImport.getRange('A3:B3').setValues([CSV_IMPORT_HEADERS]).setFontWeight('bold');
    }
    SpreadsheetApp.flush();
  });
}

function showCashCraftConnection() {
  showCashCraftAuthDialog_(false);
}

function showCashCraftRegistration() {
  showCashCraftAuthDialog_(true);
}

function showCashCraftAuthDialog_(registering) {
  const template = HtmlService.createTemplateFromFile('Connect');
  template.registering = registering;
  template.defaultAddress = CASHCRAFT_DEFAULT_ADDRESS;
  const dialog = template.evaluate().setWidth(440).setHeight(registering ? 440 : 310);
  SpreadsheetApp.getUi().showModalDialog(dialog, registering ? 'Регистрация в CashCraft' : 'Подключение к CashCraft');
}

function sendCashCraftExpense() {
  runCashCraftAction_(() => sendCashCraftRow_(EXPENSE_SHEET, EXPENSE_HEADERS, expenseInput_, '/api/transactions'));
}

function sendCashCraftBudget() {
  runCashCraftAction_(() => sendCashCraftRow_(BUDGET_SHEET, BUDGET_HEADERS, budgetInput_, '/api/budgets'));
}

function refreshCashCraftExpenses() {
  runCashCraftAction_(() => updateCashCraftSavedRows_(EXPENSE_SHEET, 8,
    ['Сумма', 'Категория', 'Описание', 'Дата', 'ID'], '/api/transactions', cashCraftSavedExpense_));
}

function refreshCashCraftBudgets() {
  runCashCraftAction_(() => updateCashCraftSavedRows_(BUDGET_SHEET, 5,
    ['Категория', 'Лимит'], '/api/budgets', cashCraftSavedBudget_));
}

function refreshCashCraftReport() {
  runCashCraftAction_(updateCashCraftReport_);
}

function showCashCraftCsvImport() {
  const dialog = HtmlService.createHtmlOutputFromFile('ImportCsv').setWidth(480).setHeight(360);
  SpreadsheetApp.getUi().showModalDialog(dialog, 'Импорт CSV');
}

function showCashCraftCsvExport() {
  const dialog = HtmlService.createHtmlOutputFromFile('ExportCsv').setWidth(440).setHeight(180);
  SpreadsheetApp.getUi().showModalDialog(dialog, 'Экспорт CSV');
}

function disconnectCashCraft() {
  runCashCraftAction_(() => {
    clearCashCraftSession_();
    SpreadsheetApp.getActiveSpreadsheet().toast('Сессия завершена.', 'CashCraft');
  });
}

function runCashCraftAction_(action) {
  try {
    action();
  } catch (error) {
    SpreadsheetApp.getUi().alert(cashCraftErrorMessage_(error, 'Не удалось выполнить действие в таблице.'));
  }
}

function withCashCraftLock_(lock, action) {
  if (!lock.tryLock(1000)) {
    throw new CashCraftError('Другая операция CashCraft ещё выполняется.');
  }
  try {
    return action();
  } finally {
    lock.releaseLock();
  }
}

function writeCashCraftRaw_(book, sheet, cells, values) {
  const sheetName = sheet.getName().replace(/'/g, "''");
  const range = "'" + sheetName + "'!" + cells;
  Sheets.Spreadsheets.Values.update({values}, book.getId(), range, {valueInputOption: 'RAW'});
}
