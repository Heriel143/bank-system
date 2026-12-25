import '../api/models.dart';

/// What each product charges to send money to someone else, in minor units,
/// as the bank's tariff sets it. The API doesn't say before a transfer, so
/// the app keeps a copy; a product's own `transfer_fee`, if the server ever
/// sends one, wins. The transfer's response has the fee actually charged.
const transferTariff = {
  'SAV-TZS': 100000, // TSh 1,000
  'CUR-TZS': 50000, // TSh 500
  'SAV-USD': 50, // US$ 0.50
  'CUR-USD': 25, // US$ 0.25
};

/// The fee for sending from [from] to an account, or null if the app can't
/// tell. Moving money between one's own accounts is free.
int? transferFee(Account from, {required bool own}) {
  if (own) return 0;
  return from.product.transferFee ?? transferTariff[from.product.code];
}

/// What each product charges to pay over TIPS and to pay a bill, as the
/// tariff sets it, for when the server doesn't say. US dollar accounts
/// don't offer either.
const tipsTariff = {'SAV-TZS': 150000, 'CUR-TZS': 100000};
const billTariff = {'SAV-TZS': 50000, 'CUR-TZS': 30000};

/// The fee to pay over TIPS from [from], or null if it can't.
int? tipsFee(Account from) => from.product.tipsFee ?? tipsTariff[from.product.code];

/// The fee to pay a bill from [from], or null if it can't.
int? billFee(Account from) => from.product.billFee ?? billTariff[from.product.code];

/// What each product charges for cash at an agent or ATM, with a code.
const cashTariff = {'SAV-TZS': 100000, 'CUR-TZS': 70000};

/// The fee for a cash code from [from], or null if it can't.
int? cashFee(Account from) => from.product.cashFee ?? cashTariff[from.product.code];

/// What a physical card costs on each product; a virtual one is free.
const cardTariff = {'SAV-TZS': 500000, 'CUR-TZS': 500000};

/// The fee for a physical card on [from], or null if it can't have cards.
int? cardFee(Account from) => from.product.cardFee ?? cardTariff[from.product.code];
