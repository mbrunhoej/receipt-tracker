import type { Messages } from './en'

/** Every text of the app in Danish. en.ts explains the parts. */
export const da: Messages = {
  languageName: 'Dansk',
  locale: 'da-DK',

  app: {
    name: 'Receipt Tracker',
    description: 'Hold styr på dine kvitteringer og deres frister.',
  },

  titles: {
    login: 'Log ind',
    register: 'Opret konto',
    home: 'Kvitteringer',
  },

  common: {
    tryAgain: 'Prøv igen',
    cancel: 'Annuller',
    saving: 'Gemmer…',
    download: 'Download',
    rightOfComplaint: 'Reklamationsret',
    warranty: 'Garanti',
    username: 'Brugernavn',
    password: 'Adgangskode',
  },

  passwordField: {
    show: 'Vis',
    hide: 'Skjul',
    showLabel: 'Vis adgangskode',
    hideLabel: 'Skjul adgangskode',
  },

  login: {
    heading: 'Log ind',
    intro: 'Se, hvilke køb der stadig er dækket.',
    submit: 'Log ind',
    busy: 'Logger ind…',
    newHere: 'Ny her?',
    createAccount: 'Opret en konto',
    incomplete: 'Skriv dit brugernavn og din adgangskode.',
    wrongCredentials: 'Brugernavnet og adgangskoden passer ikke sammen.',
    accountReady: 'Din konto er klar. Log ind for at komme i gang.',
    sessionEnded: 'Du er blevet logget ud. Log ind igen.',
  },

  register: {
    heading: 'Opret en konto',
    intro: 'Saml dine kvitteringer og deres frister ét sted.',
    submit: 'Opret konto',
    busy: 'Opretter konto…',
    haveAccount: 'Har du allerede en konto?',
    signIn: 'Log ind',
    usernameHint: '2 til 14 bogstaver eller tal. Skal starte med et bogstav.',
    passwordHint: 'Mindst 8 tegn uden mellemrum.',
    usernameMissing: 'Vælg et brugernavn.',
    usernameCharacters: 'Brug kun bogstaver og tal.',
    usernameStart: 'Start med et bogstav.',
    usernameLength: 'Brug 2 til 14 tegn.',
    passwordMissing: 'Vælg en adgangskode.',
    passwordSpaces: 'Udelad mellemrum.',
    passwordLength: 'Brug 8 til 63 tegn.',
  },

  home: {
    heading: 'Kvitteringer',
    settings: 'Indstillinger',
    signOut: 'Log ud',
    addReceipt: 'Tilføj kvittering',
    saved: (name) => `»${name}« er gemt.`,
    editToRetry: 'Rediger kvitteringen for at prøve igen.',
    receiptsNotLoaded: 'Dine kvitteringer kunne ikke hentes.',
    settingsNotLoaded: 'Dine indstillinger kunne ikke hentes, så frister udfyldes ikke automatisk.',
    searchLabel: 'Søg i kvitteringer',
    searchPlaceholder: 'Søg efter navn eller butik',
    sortLabel: 'Sortér kvitteringer',
    sort: {
      newest: 'Nyeste først',
      deadline: 'Næste frist først',
      name: 'Navn A til Å',
    },
    filterLabel: 'Filtrer kvitteringer',
    filters: {
      all: 'Alle',
      soon: 'Udløber snart',
      covered: 'Dækket',
      expired: 'Udløbet',
      none: 'Ingen frister',
    },
    loading: 'Henter dine kvitteringer…',
    emptyHeading: 'Ingen kvitteringer endnu',
    emptyText:
      'Tilføj noget, du har købt, og se her, hvor længe du kan reklamere over det eller bruge garantien.',
    addFirst: 'Tilføj din første kvittering',
    noMatches: 'Ingen kvitteringer passer',
    showAll: 'Vis alle kvitteringer',
    showMore: (left) => `Vis flere (${left} tilbage)`,
  },

  receipt: {
    edit: 'Rediger',
    noShop: 'Ingen butik angivet',
    bought: 'Købt',
    noPurchaseDate: 'Ingen købsdato',
  },

  deadline: {
    none: 'Ikke angivet',
    expired: 'Udløbet',
    today: 'Sidste dag i dag',
    days: (days) => (days === 1 ? '1 dag tilbage' : `${days} dage tilbage`),
    months: (months) => `${months} måneder tilbage`,
    years: (years, months) =>
      months ? `${years} år ${months} md. tilbage` : `${years} år tilbage`,
  },

  receiptForm: {
    addHeading: 'Tilføj en kvittering',
    editHeading: 'Rediger kvittering',
    name: 'Hvad har du købt?',
    shop: 'Butik',
    purchaseDate: 'Købsdato',
    rightOfComplaintUntil: 'Reklamationsret til og med',
    warrantyUntil: 'Garanti til og med',
    saveNew: 'Gem kvittering',
    saveChanges: 'Gem ændringer',
    nameMissing: 'Giv kvitteringen et navn.',
    dateIncomplete: 'Skriv en hel dato, eller ryd feltet.',
    beforePurchase: 'Datoen ligger før købsdatoen.',
  },

  files: {
    attached: 'Vedhæftede filer',
    addToNew: 'Billede eller PDF af kvitteringen',
    addToExisting: 'Tilføj et billede eller en PDF',
    choose: 'Vælg filer',
    toAttach: 'Filer, der vedhæftes',
    remove: 'Fjern',
    delete: 'Slet',
    keep: 'Behold',
    willBeDeleted: 'Slettes, når du gemmer',
    rename: 'Omdøb',
    keepName: 'Behold navn',
    newName: 'Nyt navn',
    nameMissing: 'Giv filen et navn.',
    extensionAdded: (extension) => `»${extension}« føjes til navnet.`,
    rejected: (name, reason) => `»${name}«: ${reason}`,
    empty: 'Filen er tom.',
    tooLarge: 'Filen er større end 50 MB.',
    notDeleted: (name, reason) => `»${name}« kunne ikke slettes. ${reason}`,
    notRenamed: (name, reason) => `»${name}« kunne ikke omdøbes. ${reason}`,
    notAttached: (name, reason) => `»${name}« kunne ikke vedhæftes. ${reason}`,
    notOpened: (name, reason) => `»${name}« kunne ikke åbnes. ${reason}`,
    show: 'Vis',
    opening: 'Åbner…',
    pictureNotShown:
      'Denne browser kan ikke vise denne type billede. Download det for at åbne det i en anden app.',
    close: 'Luk',
  },

  settings: {
    heading: 'Indstillinger',
    intro:
      'Nye kvitteringer får disse frister, regnet fra købsdatoen. Du kan stadig ændre dem på hver kvittering, og kvitteringer, du allerede har gemt, ændres ikke.',
    rightOfComplaintMonths: 'Reklamationsret (måneder)',
    warrantyMonths: 'Garanti (måneder)',
    zeroHint: 'Skriv 0 for at lade datoen være tom.',
    invalidMonths: (max) => `Skriv et helt tal fra 0 til ${max}.`,
    save: 'Gem indstillinger',
  },

  errors: {
    unreachable: 'Der er ikke forbindelse til serveren. Tjek din forbindelse, og prøv igen.',
    unexpectedAnswer: 'Serveren sendte et uventet svar. Prøv igen.',
    server: 'Noget gik galt på serveren. Prøv igen om lidt.',
    downloadInterrupted: 'Download af filen blev afbrudt. Prøv igen.',
    fileNotFound: 'Filen findes ikke længere.',
    rejected: (reason) => `Serveren accepterede ikke dette: ${reason}`,
    unknown: 'Noget gik galt. Prøv igen.',
  },

  serverReasons: {
    // user-manager
    'Registration is closed.': 'Der kan ikke oprettes flere konti her.',
    'Username already exists.': 'Brugernavnet er optaget.',
    'Username must be alpha numeric.': 'Brugernavnet må kun indeholde bogstaver og tal.',
    'Username must start with a letter.': 'Brugernavnet skal starte med et bogstav.',
    'Username must have a lenght of at least 2 digits.': 'Brugernavnet skal have mindst 2 tegn.',
    'Username must have a lenght of maximum 14 digits.': 'Brugernavnet må højst have 14 tegn.',
    'Password must be valid UTF-8.': 'Adgangskoden indeholder tegn, der ikke kan bruges.',
    'Password must have a lenght of at least 8 digits.': 'Adgangskoden skal have mindst 8 tegn.',
    'Password must have a lenght of maximum 63 digits.': 'Adgangskoden må højst have 63 tegn.',
    'Password must not contain empty space.': 'Adgangskoden må ikke indeholde mellemrum.',
    'Password must not be longer than 72 bytes.':
      'Adgangskoden er for lang. Bogstaver som æ, ø og å og symboler tæller som mere end ét tegn.',
    // receipt-manager
    'Receipt not found.': 'Kvitteringen findes ikke længere.',
    'File not found.': 'Filen findes ikke længere.',
    'You cannot have more receipts.': 'Du har nået det højeste antal kvitteringer.',
    'The receipt cannot have more files.': 'Kvitteringen kan ikke have flere filer.',
    // file-vault
    'Your storage is full.': 'Din lagerplads er brugt op. Slet filer, du ikke længere har brug for.',
    'File is too large.': 'Filen er for stor.',
    'Only pictures and PDF files can be stored.': 'Kun billeder og PDF-filer kan vedhæftes.',
    'File name must not contain a null character.': 'Filnavnet indeholder tegn, der ikke kan bruges.',
    'File name contains characters that cannot be stored.':
      'Filnavnet indeholder tegn, der ikke kan bruges.',
    'File name must not be longer than 255 characters.': 'Filnavnet må højst have 255 tegn.',
    // Any service
    'Too many attempts. Try again later.': 'For mange forsøg. Vent lidt, og prøv igen.',
    'Request body is too large.': 'Det er mere, end serveren kan tage imod.',
    'Request body could not be parsed.': 'Serveren kunne ikke læse forespørgslen. Prøv igen.',
  },
}
