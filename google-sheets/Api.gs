const CASHCRAFT_SESSION_KEY = 'cashcraft.session';
const CASHCRAFT_DEFAULT_ADDRESS = 'https://136.234.171.86';

class CashCraftError extends Error {}

function cashCraftErrorMessage_(error, fallback) {
  return error instanceof CashCraftError ? error.message : fallback;
}

function registerCashCraft(address, username, password) {
  const unconfirmed = 'Не удалось подтвердить регистрацию. Попробуйте войти через «Подключиться» перед повторной попыткой.';
  try {
    const origin = cashCraftOrigin_(address);
    if (typeof username !== 'string' || !username.trim() || typeof password !== 'string' || !password) {
      throw new CashCraftError('Введите логин и пароль.');
    }

    const account = fetchCashCraft_(origin, '/api/auth/register', {
      method: 'post', json: {username: username.trim(), password}, expectedStatus: 201, write: true, unconfirmed,
      statusMessages: {
        400: 'Проверьте формат логина и пароля.',
        409: 'Этот логин уже занят. Выберите другой или войдите через «Подключиться».',
        429: 'Слишком много запросов. Попробуйте позже.',
      },
    });
    if (!account || typeof account.id !== 'string' || !account.id) throw new CashCraftError(unconfirmed);
    return {ok: true};
  } catch (error) {
    return {ok: false, message: cashCraftErrorMessage_(error, 'Не удалось зарегистрироваться в CashCraft.')};
  }
}

function connectCashCraft(address, username, password) {
  try {
    const origin = cashCraftOrigin_(address);
    const attempt = Utilities.getUuid();
    const properties = PropertiesService.getUserProperties();
    withCashCraftLock_(LockService.getUserLock(), () => {
      properties.setProperty(CASHCRAFT_SESSION_KEY, JSON.stringify({attempt}));
    });

    let session;
    try {
      if (typeof username !== 'string' || !username.trim() || typeof password !== 'string' || !password) {
        throw new CashCraftError('Введите логин и пароль.');
      }

      const login = fetchCashCraft_(origin, '/api/auth/login', {
        method: 'post', json: {username: username.trim(), password}, expectedStatus: 200,
      });
      if (!login || login.token_type !== 'Bearer' || typeof login.access_token !== 'string' ||
          !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(login.access_token) || login.access_token.trim() !== login.access_token) {
        throw new CashCraftError('API вернул некорректный ответ при входе.');
      }
      session = {origin, token: login.access_token};
    } finally {
      withCashCraftLock_(LockService.getUserLock(), () => {
        const current = readCashCraftSession_(properties);
        if (!current || current.attempt !== attempt) {
          throw new CashCraftError('Попытка входа отменена.');
        }
        if (session) properties.setProperty(CASHCRAFT_SESSION_KEY, JSON.stringify(session));
        else properties.deleteProperty(CASHCRAFT_SESSION_KEY);
      });
    }
    return {ok: true};
  } catch (error) {
    return {ok: false, message: cashCraftErrorMessage_(error, 'Не удалось подключиться к CashCraft.')};
  }
}

function cashCraftOrigin_(address) {
  const url = typeof address === 'string' ? address.trim().toLowerCase() : '';
  const match = url.match(/^https:\/\/([a-z0-9.-]+)(?::([0-9]{1,5}))?\/?$/);
  if (match) {
    const [, host, portText] = match;
    const labels = host.split('.');
    const lastLabel = labels[labels.length - 1];
    const validIPv4 = labels.length === 4 &&
      labels.every(label => /^(0|[1-9][0-9]{0,2})$/.test(label) && Number(label) <= 255);
    const validDNSName = host.length <= 253 && labels.length > 1 && /[a-z]/.test(lastLabel) &&
      !/^0x[0-9a-f]*$/.test(lastLabel) &&
      labels.every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label));
    const port = portText === undefined ? 443 : Number(portText);
    if ((validIPv4 || validDNSName) && port > 0 && port <= 65535) {
      return 'https://' + host + (port === 443 ? '' : ':' + port);
    }
  }
  throw new CashCraftError('Введите HTTPS-адрес Gateway без пути: например, ' + CASHCRAFT_DEFAULT_ADDRESS + '.');
}

function readCashCraftSession_(properties) {
  const saved = properties.getProperty(CASHCRAFT_SESSION_KEY);
  return saved ? JSON.parse(saved) : null;
}

function clearCashCraftSession_() {
  withCashCraftLock_(LockService.getUserLock(), () => {
    PropertiesService.getUserProperties().deleteProperty(CASHCRAFT_SESSION_KEY);
  });
}

function cashCraftRequest_(path, options) {
  const properties = PropertiesService.getUserProperties();
  const session = readCashCraftSession_(properties);
  if (!session || !session.token) throw new CashCraftError('Выберите CashCraft → Подключиться.');

  return fetchCashCraft_(session.origin, path, options, session.token, () => {
    withCashCraftLock_(LockService.getUserLock(), () => {
      const current = readCashCraftSession_(properties);
      // A late 401 from an old request must not clear a newer login.
      if (current && current.origin === session.origin && current.token === session.token) {
        properties.deleteProperty(CASHCRAFT_SESSION_KEY);
      }
    });
  });
}

function fetchCashCraft_(origin, path, options, token, onUnauthorized) {
  const request = {
    method: options.method,
    followRedirects: false,
    muteHttpExceptions: true,
    validateHttpsCertificates: true,
    headers: {Accept: options.accept || 'application/json'},
  };
  if (token) request.headers.Authorization = 'Bearer ' + token;
  if (options.json !== undefined) {
    request.contentType = 'application/json';
    request.payload = JSON.stringify(options.json);
  }
  if (options.bytes !== undefined) {
    request.contentType = 'text/csv; charset=utf-8';
    request.payload = options.bytes;
  }

  const unconfirmed = options.unconfirmed ||
    'Не удалось подтвердить сохранение. Проверьте данные через API перед повторной отправкой.';
  let response;
  try {
    response = UrlFetchApp.fetch(origin + path, request);
  } catch (_) {
    throw new CashCraftError(options.write ? unconfirmed : 'Не удалось связаться с API.');
  }

  const status = response.getResponseCode();
  if (status === 401) {
    if (!onUnauthorized) throw new CashCraftError('Неверный логин или пароль.');
    onUnauthorized();
    throw new CashCraftError('Сессия недействительна или истекла. Подключитесь снова.');
  }
  if (status >= 300 && status < 400) {
    throw new CashCraftError('Gateway вернул перенаправление. Проверьте HTTPS-адрес.');
  }
  if (options.write && (status >= 500 || status === 408)) throw new CashCraftError(unconfirmed);
  if (status === options.expectedStatus && options.accept === 'text/csv') return response;

  let body;
  try {
    body = JSON.parse(response.getContentText('UTF-8'));
  } catch (_) {
    if (status === options.expectedStatus) {
      throw new CashCraftError(options.write ? unconfirmed : 'API вернул некорректный JSON.');
    }
  }
  if (status !== options.expectedStatus) {
    if (options.write && status >= 200 && status < 300) throw new CashCraftError(unconfirmed);
    const statusMessage = options.statusMessages && options.statusMessages[status];
    const reason = token && body && typeof body.error === 'string' && body.error.trim();
    throw new CashCraftError(statusMessage || reason || 'API вернул HTTP ' + status + '.');
  }
  return body;
}
