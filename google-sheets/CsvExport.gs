function exportCashCraftCsv() {
  try {
    const response = cashCraftRequest_('/api/transactions/export.csv', {
      method: 'get', accept: 'text/csv', expectedStatus: 200,
    });
    const headers = response.getHeaders();
    const typeHeader = Object.keys(headers).find(name => name.toLowerCase() === 'content-type');
    if (!typeHeader || String(headers[typeHeader]).split(';', 1)[0].trim().toLowerCase() !== 'text/csv') {
      throw new CashCraftError('API вернул ответ не в формате CSV.');
    }

    const bytes = response.getContent();
    if (bytes.length > CSV_DIALOG_MAX_BYTES) {
      return {ok: false, tooLarge: true, message: 'Выгрузка больше 1 МиБ. Скачайте полный файл через HTTP API.'};
    }
    if (bytes.length === 0) throw new CashCraftError('API вернул пустой ответ вместо CSV.');
    return {ok: true, base64: Utilities.base64Encode(bytes)};
  } catch (error) {
    return {ok: false, message: cashCraftErrorMessage_(error, 'Не удалось экспортировать CSV.')};
  }
}
