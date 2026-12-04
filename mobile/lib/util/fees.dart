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
