/**
 * Every text of the app in English, by where it is shown. This file decides which texts exist: the
 * other languages must have the same ones, or the build fails. A text with a value in it is a function.
 */
export const en = {
  /** What the language calls itself, for the button that switches to it. */
  languageName: 'English',
  /** Decides how dates are written and names are sorted. */
  locale: 'en-GB',

  app: {
    name: 'Receipt Tracker',
    description: 'Keep your receipts and the deadlines attached to them.',
  },

  /** The title of the browser tab on each page. */
  titles: {
    login: 'Sign in',
    register: 'Create account',
    home: 'Receipts',
  },

  /** Used in several places. */
  common: {
    tryAgain: 'Try again',
    cancel: 'Cancel',
    saving: 'Saving…',
    download: 'Download',
    rightOfComplaint: 'Right of complaint',
    warranty: 'Warranty',
    username: 'Username',
    password: 'Password',
  },

  passwordField: {
    show: 'Show',
    hide: 'Hide',
    showLabel: 'Show password',
    hideLabel: 'Hide password',
  },

  login: {
    heading: 'Sign in',
    intro: 'See which purchases are still covered.',
    submit: 'Sign in',
    busy: 'Signing in…',
    newHere: 'New here?',
    createAccount: 'Create an account',
    incomplete: 'Enter your username and password.',
    wrongCredentials: 'That username and password do not match.',
    accountReady: 'Your account is ready. Sign in to start.',
    sessionEnded: 'Your session has ended. Sign in again.',
  },

  register: {
    heading: 'Create an account',
    intro: 'Keep receipts and their deadlines in one place.',
    submit: 'Create account',
    busy: 'Creating account…',
    haveAccount: 'Already have an account?',
    signIn: 'Sign in',
    usernameHint: '2 to 14 letters or numbers, starting with a letter.',
    passwordHint: 'At least 8 characters, without spaces.',
    usernameMissing: 'Choose a username.',
    usernameCharacters: 'Use only letters and numbers.',
    usernameStart: 'Start with a letter.',
    usernameLength: 'Use 2 to 14 characters.',
    passwordMissing: 'Choose a password.',
    passwordSpaces: 'Leave out spaces.',
    passwordLength: 'Use 8 to 63 characters.',
  },

  home: {
    heading: 'Receipts',
    settings: 'Settings',
    signOut: 'Sign out',
    addReceipt: 'Add receipt',
    saved: (name: string) => `Saved “${name}”.`,
    editToRetry: 'Edit the receipt to try again.',
    receiptsNotLoaded: 'Your receipts could not be loaded.',
    settingsNotLoaded: 'Your settings could not be loaded, so deadlines are not filled in.',
    searchLabel: 'Search receipts',
    searchPlaceholder: 'Search by name or shop',
    sortLabel: 'Sort receipts',
    sort: {
      newest: 'Newest first',
      deadline: 'Next deadline first',
      name: 'Name A to Z',
    },
    filterLabel: 'Filter receipts',
    filters: {
      all: 'All',
      soon: 'Ending soon',
      covered: 'Covered',
      expired: 'Expired',
      none: 'No deadlines',
    },
    loading: 'Loading your receipts…',
    emptyHeading: 'No receipts yet',
    emptyText:
      'Add something you bought, and see here how long you can complain about it or claim the warranty.',
    addFirst: 'Add your first receipt',
    noMatches: 'No receipts match',
    showAll: 'Show all receipts',
    showMore: (left: number) => `Show more (${left} left)`,
  },

  receipt: {
    edit: 'Edit',
    noShop: 'No shop given',
    bought: 'Bought',
    noPurchaseDate: 'No purchase date',
  },

  deadline: {
    none: 'Not set',
    expired: 'Expired',
    today: 'Last day today',
    days: (days: number) => (days === 1 ? '1 day left' : `${days} days left`),
    months: (months: number) => `${months} months left`,
    years: (years: number, months: number) =>
      months ? `${years} yr ${months} mo left` : `${years} years left`,
  },

  receiptForm: {
    addHeading: 'Add a receipt',
    editHeading: 'Edit receipt',
    name: 'What did you buy?',
    shop: 'Shop',
    purchaseDate: 'Purchase date',
    rightOfComplaintUntil: 'Right of complaint until',
    warrantyUntil: 'Warranty until',
    saveNew: 'Save receipt',
    saveChanges: 'Save changes',
    nameMissing: 'Give the receipt a name.',
    dateIncomplete: 'Enter a complete date, or clear it.',
    beforePurchase: 'This is before the purchase date.',
  },

  files: {
    attached: 'Attached files',
    addToNew: 'Photo or PDF of the receipt',
    addToExisting: 'Add a photo or PDF',
    choose: 'Choose files',
    toAttach: 'Files to attach',
    remove: 'Remove',
    delete: 'Delete',
    keep: 'Keep',
    willBeDeleted: 'Will be deleted when you save',
    rename: 'Rename',
    keepName: 'Keep name',
    newName: 'New name',
    nameMissing: 'Give the file a name.',
    extensionAdded: (extension: string) => `“${extension}” is added to the name.`,
    rejected: (name: string, reason: string) => `“${name}”: ${reason}`,
    empty: 'The file is empty.',
    tooLarge: 'The file is larger than 50 MB.',
    notDeleted: (name: string, reason: string) => `“${name}” could not be deleted. ${reason}`,
    notRenamed: (name: string, reason: string) => `“${name}” could not be renamed. ${reason}`,
    notAttached: (name: string, reason: string) => `“${name}” could not be attached. ${reason}`,
    notOpened: (name: string, reason: string) => `“${name}” could not be opened. ${reason}`,
    show: 'Show',
    opening: 'Opening…',
    pictureNotShown:
      'This browser cannot show this kind of picture. Download it to open it in another app.',
    close: 'Close',
  },

  settings: {
    heading: 'Settings',
    intro:
      'New receipts get these deadlines, counted from the purchase date. You can still change them on each receipt, and receipts you have already saved stay as they are.',
    rightOfComplaintMonths: 'Right of complaint (months)',
    warrantyMonths: 'Warranty (months)',
    zeroHint: 'Enter 0 to leave the date blank.',
    invalidMonths: (max: number) => `Enter a whole number from 0 to ${max}.`,
    save: 'Save settings',
  },

  errors: {
    unreachable: 'Could not reach the server. Check your connection and try again.',
    unexpectedAnswer: 'The server sent an unexpected answer. Try again.',
    server: 'Something went wrong on the server. Try again in a moment.',
    downloadInterrupted: 'The download was interrupted. Try again.',
    fileNotFound: 'The file no longer exists.',
    /** The server gave a reason that is not in serverReasons. */
    rejected: (reason: string) => `The server did not accept this: ${reason}`,
    unknown: 'Something went wrong. Try again.',
  },

  /**
   * What to show for the reasons the services give. The left side is the exact text a service sends,
   * without the status in front, so it is the same in every language, mistakes included.
   */
  serverReasons: {
    // user-manager
    'Registration is closed.': 'No more accounts can be created here.',
    'Username already exists.': 'That username is taken.',
    'Username must be alpha numeric.': 'The username can only have letters and numbers.',
    'Username must start with a letter.': 'The username must start with a letter.',
    'Username must have a lenght of at least 2 digits.':
      'The username must have at least 2 characters.',
    'Username must have a lenght of maximum 14 digits.':
      'The username can have at most 14 characters.',
    'Password must be valid UTF-8.': 'The password has characters that cannot be used.',
    'Password must have a lenght of at least 8 digits.':
      'The password must have at least 8 characters.',
    'Password must have a lenght of maximum 63 digits.':
      'The password can have at most 63 characters.',
    'Password must not contain empty space.': 'The password cannot contain spaces.',
    'Password must not be longer than 72 bytes.':
      'The password is too long. Letters such as æ, ø and å and symbols count as more than one character.',
    // receipt-manager
    'Receipt not found.': 'The receipt no longer exists.',
    'File not found.': 'The file no longer exists.',
    'You cannot have more receipts.': 'You have reached the largest number of receipts.',
    'The receipt cannot have more files.': 'The receipt has as many files as it can have.',
    // file-vault
    'Your storage is full.': 'Your storage is full. Delete files you no longer need.',
    'File is too large.': 'The file is too large.',
    'Only pictures and PDF files can be stored.': 'Only pictures and PDF files can be attached.',
    'File name must not contain a null character.': 'The file name has characters that cannot be used.',
    'File name contains characters that cannot be stored.':
      'The file name has characters that cannot be used.',
    'File name must not be longer than 255 characters.':
      'The file name can have at most 255 characters.',
    // Any service
    'Too many attempts. Try again later.': 'Too many attempts. Wait a while and try again.',
    'Request body is too large.': 'That is more than the server accepts.',
    'Request body could not be parsed.': 'The server could not read the request. Try again.',
  },
}

/** The texts every language has. */
export type Messages = typeof en
