BEGIN;

-- The world outside the bank, simulated: other banks and phone wallets on
-- TIPS, GePG's government bills, and the billers. Nothing here is real, and
-- nothing here is the bank's own money: core keeps that.

-- TIPS: other banks, and mobile money wallets.
CREATE TABLE institutions (
    code text PRIMARY KEY CHECK (code ~ '^[A-Z0-9]{2,12}$'),
    kind text NOT NULL CHECK (kind IN ('bank', 'wallet', 'merchants')), -- merchants: never listed on TIPS
    name text NOT NULL
);

-- Accounts known by name. Any other well-formed number gets a made-up name,
-- so demos always find someone; one ending in 000 doesn't exist.
CREATE TABLE institution_accounts (
    institution text NOT NULL REFERENCES institutions (code),
    account     text NOT NULL, -- an account number, or a phone as 255XXXXXXXXX
    name        text NOT NULL,
    PRIMARY KEY (institution, account)
);

-- GePG bills, by control number.
CREATE TABLE gepg_bills (
    control_number text        PRIMARY KEY CHECK (control_number ~ '^99[0-9]{10}$'),
    institution    text        NOT NULL,
    description    text        NOT NULL,
    payer          text        NOT NULL,
    amount         bigint      NOT NULL CHECK (amount > 0), -- minor units
    paid           bigint      NOT NULL DEFAULT 0 CHECK (paid >= 0 AND paid <= amount),
    currency       text        NOT NULL DEFAULT 'TZS',
    pay_type       text        NOT NULL CHECK (pay_type IN ('exact', 'partial')),
    due_date       date        NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);

-- Billers: power, water, TV, airtime, schools, insurance, merchants.
CREATE TABLE billers (
    code        text    PRIMARY KEY CHECK (code ~ '^[A-Z0-9_]{2,20}$'),
    category    text    NOT NULL CHECK (category IN
                    ('electricity', 'water', 'tv', 'airtime', 'school', 'insurance', 'merchant')),
    name        text    NOT NULL,
    ref_label   text    NOT NULL, -- what the reference is called: "Meter number"
    ref_label_sw text   NOT NULL,
    ref_pattern text    NOT NULL, -- a regular expression it must match
    min_amount  bigint  NOT NULL CHECK (min_amount > 0),
    max_amount  bigint  NOT NULL CHECK (max_amount >= min_amount),
    gives_token boolean NOT NULL DEFAULT false, -- LUKU: a 20-digit token to type into the meter
    sort        int     NOT NULL DEFAULT 0
);

-- Every payment in from the bank, by the bank's own reference: the same
-- reference again gets the same answer, whatever it was.
CREATE TABLE credits (
    ref         text        PRIMARY KEY CHECK (length(ref) BETWEEN 1 AND 100),
    rail        text        NOT NULL CHECK (rail IN ('tips', 'gepg', 'biller')),
    target      text        NOT NULL, -- institution, control number, or biller
    account     text        NOT NULL DEFAULT '', -- account, phone, or bill reference
    amount      bigint      NOT NULL CHECK (amount > 0),
    accepted    boolean     NOT NULL,
    reason      text        NOT NULL DEFAULT '', -- why not, when refused
    receipt     text        NOT NULL DEFAULT '',
    token       text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX credits_rail_idx ON credits (rail, created_at);

INSERT INTO institutions (code, kind, name) VALUES
    ('CRDB', 'bank', 'CRDB Bank'),
    ('NMB', 'bank', 'NMB Bank'),
    ('NBC', 'bank', 'NBC Bank'),
    ('STANBIC', 'bank', 'Stanbic Bank'),
    ('EXIM', 'bank', 'Exim Bank'),
    ('MPESA', 'wallet', 'M-Pesa'),
    ('AIRTEL', 'wallet', 'Airtel Money'),
    ('MIXX', 'wallet', 'Mixx by Yas'),
    ('HALOPESA', 'wallet', 'HaloPesa');

INSERT INTO institution_accounts (institution, account, name) VALUES
    ('MPESA', '255754123456', 'Neema Lyimo'),
    ('MPESA', '255755000111', 'Juma Hassan'),
    ('AIRTEL', '255784222333', 'Rehema Mushi'),
    ('MIXX', '255714444555', 'Daudi Massawe'),
    ('HALOPESA', '255624666777', 'Zawadi Kimaro'),
    ('CRDB', '0152345678901', 'Upendo Mrema'),
    ('NMB', '20110034567', 'Faraja Ngowi'),
    ('NBC', '011103045678', 'Salma Abdallah'),
    ('STANBIC', '9120001234567', 'Peter Kisanga'),
    ('EXIM', '0300456789', 'Halima Saidi');

INSERT INTO gepg_bills (control_number, institution, description, payer, amount, pay_type, due_date) VALUES
    ('991234567890', 'Dar es Salaam City Council', 'Business licence renewal', 'Baraka Kweka', 15000000, 'exact', '2027-01-31'),
    ('991234567891', 'Tanzania Revenue Authority', 'Motor vehicle licence', 'Amina Juma', 25000000, 'exact', '2027-01-31'),
    ('991234567892', 'Muhimbili National Hospital', 'Hospital bill', 'Grace Mushi', 8750000, 'partial', '2027-02-28'),
    ('991234567893', 'Land Transport Regulatory Authority', 'Driving licence', 'Baraka Kweka', 7000000, 'exact', '2027-03-31'),
    ('991234567894', 'Tanzania Revenue Authority', 'Property tax', 'Amina Juma', 12000000, 'partial', '2027-06-30'),
    ('991234567895', 'Immigration Department', 'Passport application', 'Grace Mushi', 15000000, 'exact', '2027-02-15'),
    ('991234567896', 'University of Dar es Salaam', 'Tuition, semester 2', 'Baraka Kweka', 65000000, 'partial', '2027-03-15'),
    ('991234567897', 'Ilala Municipal Council', 'Market levy', 'Amina Juma', 1500000, 'exact', '2026-11-30'); -- past due

INSERT INTO billers (code, category, name, ref_label, ref_label_sw, ref_pattern, min_amount, max_amount, gives_token, sort) VALUES
    ('LUKU', 'electricity', 'TANESCO LUKU', 'Meter number', 'Namba ya mita', '^[0-9]{11}$', 100000, 100000000, true, 10),
    ('DAWASA', 'water', 'DAWASA', 'Customer number', 'Namba ya mteja', '^[0-9]{8,10}$', 100000, 100000000, false, 20),
    ('AZAM', 'tv', 'Azam TV', 'Smartcard number', 'Namba ya kadi', '^[0-9]{10,12}$', 500000, 20000000, false, 30),
    ('DSTV', 'tv', 'DStv', 'Smartcard number', 'Namba ya kadi', '^[0-9]{10}$', 1000000, 30000000, false, 31),
    ('TTCL_FIBER', 'tv', 'TTCL Fiber', 'Account number', 'Namba ya akaunti', '^[0-9]{8}$', 3000000, 50000000, false, 32),
    ('AIR_VODACOM', 'airtime', 'Vodacom airtime', 'Phone number', 'Namba ya simu', '^255(74|75|76)[0-9]{7}$', 50000, 10000000, false, 40),
    ('AIR_AIRTEL', 'airtime', 'Airtel airtime', 'Phone number', 'Namba ya simu', '^255(68|69|78)[0-9]{7}$', 50000, 10000000, false, 41),
    ('AIR_YAS', 'airtime', 'Yas airtime', 'Phone number', 'Namba ya simu', '^255(65|67|71|77)[0-9]{7}$', 50000, 10000000, false, 42),
    ('AIR_HALOTEL', 'airtime', 'Halotel airtime', 'Phone number', 'Namba ya simu', '^255(61|62)[0-9]{7}$', 50000, 10000000, false, 43),
    ('SCHOOL_FEZA', 'school', 'Feza Schools', 'Student number', 'Namba ya mwanafunzi', '^FZ[0-9]{6}$', 1000000, 500000000, false, 50),
    ('SCHOOL_ISM', 'school', 'International School of Moshi', 'Student number', 'Namba ya mwanafunzi', '^ISM[0-9]{5}$', 1000000, 900000000, false, 51),
    ('JUBILEE', 'insurance', 'Jubilee Insurance', 'Policy number', 'Namba ya bima', '^JB[0-9]{8}$', 1000000, 500000000, false, 60),
    ('NHIF', 'insurance', 'NHIF', 'Member number', 'Namba ya mwanachama', '^[0-9]{9}$', 1000000, 200000000, false, 61),
    ('MERCHANT', 'merchant', 'Lipa kwa simu merchants', 'Merchant number', 'Namba ya mfanyabiashara', '^[0-9]{6,8}$', 10000, 500000000, false, 70);

-- Known merchants, by number: the rest get made-up shop names. They hang off
-- an institution of their own kind, which TIPS never lists.
INSERT INTO institutions (code, kind, name) VALUES ('MERCHANT', 'merchants', 'Merchants');
INSERT INTO institution_accounts (institution, account, name) VALUES
    ('MERCHANT', '123456', 'Mama Ntilie Kitchen'),
    ('MERCHANT', '654321', 'Kariakoo Electronics');

COMMIT;
